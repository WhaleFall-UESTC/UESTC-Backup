package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io/fs"
	"strings"
	"testing"
)

func TestAccountProfile(t *testing.T) {
	dir := t.TempDir()
	api := startServer(t, dir)
	sign := func(user, email, phone string, code int) {
		raw, _ := json.Marshal(map[string]string{"username": user, "email": email, "phone": phone, "password": testSecret + "alice"})
		api.request(t, "POST", "/auth/signup", raw, code)
	}
	sign("alice", "", "", 400)
	sign("alice", "not-an-email", "", 400)
	sign("alice", "", "123", 400)
	sign("alice", "Alice@Example.org", "", 201)
	sign("bob", "alice@example.org", "", 409)
	sign("bob", "", "13800000001", 201)
	owner := api.login(t, "alice")
	api.token = owner.token
	get := func() map[string]string {
		raw := api.request(t, "GET", "/auth/profile", nil, 200)
		var p map[string]string
		if err := json.Unmarshal(raw, &p); err != nil || len(p) != 4 {
			t.Fatalf("unexpected profile fields: %v", err)
		}
		return p
	}
	if p := get(); p["username"] != "alice" || p["email"] != "alice@example.org" || p["avatar"] != "😅" {
		t.Fatal("unexpected initial profile")
	}
	update := func(name, phone, avatar string, code int) {
		raw, _ := json.Marshal(map[string]string{"username": name, "email": "me@example.org", "phone": phone, "avatar": avatar})
		api.request(t, "PUT", "/auth/profile", raw, code)
	}
	update("bob", "", "😎", 409)
	update("new", "13800000001", "😎", 409)
	update("new", "", "https://example.com/a.png", 400)
	if p := get(); p["username"] != "alice" || p["email"] != "alice@example.org" {
		t.Fatal("partial profile update")
	}
	update("new", "13800000002", "😎", 200)
	api.server.Close()
	api.store.Close()
	api = startServer(t, dir)
	login := func(user string, code int) {
		raw := api.request(t, "POST", "/auth/login", []byte(fmt.Sprintf(`{"username":%q,"password":%q}`, user, testSecret+"alice")), code)
		if code != 200 {
			return
		}
		var reply struct{ Token string }
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatal(err)
		}
		api.token = reply.Token
		api.checkJSON(t, "GET", "/repos", "", fmt.Sprintf(`[{"id":%q}]`, owner.id))
		if p := get(); p["username"] != "new" || p["avatar"] != "😎" {
			t.Fatal("lost profile after restart")
		}
		api.request(t, "POST", "/auth/logout", nil, 204)
		api.request(t, "GET", "/auth/profile", nil, 401)
	}
	for _, user := range []string{"new", "ME@example.org", "13800000002"} {
		login(user, 200)
	}
	login("alice", 401)
	login("alice@example.org", 401)
}

func TestProfileUpgrade(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	id := strings.Repeat("a", 32)
	block := strings.Repeat("a", 64)
	s.request(t, "PUT", "/blocks/"+block, []byte("sample"), 204)
	putVersion(t, s, id, block)
	s.server.Close()
	// 模拟升级前只保存了账号摘要的数据库。
	if _, err := s.store.db.Exec("DROP TABLE IF EXISTS account_logins; ALTER TABLE accounts DROP COLUMN IF EXISTS profile"); err != nil {
		t.Fatal(err)
	}
	s.store.Close()
	api := startServer(t, dir)
	old := api.login(t, "test")
	old.request(t, "GET", "/versions/"+id, nil, 200)
	api.token = old.token
	api.request(t, "PUT", "/auth/profile", []byte(`{"username":"test","email":"user@example.net","avatar":"😅"}`), 200)
	if api.login(t, "test").id != s.id {
		t.Fatal("repository changed on profile upgrade")
	}
}

func TestAvatarFormat(t *testing.T) {
	avatar := func(size int) string {
		t.Helper()
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, size, size)), nil); err != nil {
			t.Fatal(err)
		}
		return avatarPrefix + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	if !validAvatar(avatar(192)) {
		t.Fatal("validAvatar(192px JPEG) = false, want true")
	}
	for _, sample := range []string{avatar(257), avatarPrefix + "bad", avatarPrefix + "YWJj", "data:image/svg+xml;base64,YWJj"} {
		if validAvatar(sample) {
			t.Error("validAvatar(invalid image) = true, want false")
		}
	}
}

func TestConcurrentSignup(t *testing.T) {
	api := startServer(t, t.TempDir())
	results := make(chan error, 2)
	for _, name := range []string{"alpha", "beta"} {
		go func() {
			p := profile{Username: name, Email: "same@example.org", Avatar: defaultAvatar}
			results <- api.store.createAccount(t.Context(), p, testSecret+name)
		}()
	}
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	if !errors.Is(a, fs.ErrExist) || b != nil {
		t.Fatalf("createAccount(same email) = %v, %v, want conflict and success", a, b)
	}
}
