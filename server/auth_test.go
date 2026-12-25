package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

var testSecret = rand.Text()

func loginBody(name string) []byte {
	return []byte(fmt.Sprintf(`{"username":%q,"password":%q}`, name, testSecret+name))
}

func (s testRepo) register(t *testing.T, name string) testRepo {
	t.Helper()
	s.base, s.token = s.origin, ""
	s.request(t, "POST", "/auth/register", loginBody(name), 201)
	return s.login(t, name)
}

func (s testRepo) login(t *testing.T, name string) testRepo {
	t.Helper()
	s.base, s.token = s.origin, ""
	raw := s.request(t, "POST", "/auth/login", loginBody(name), 200)
	var reply struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Token == "" {
		t.Fatal("login did not return a token")
	}
	s.token = reply.Token
	var repos []struct {
		ID string `json:"id"`
	}
	raw = s.request(t, "GET", "/repos", nil, 200)
	if json.Unmarshal(raw, &repos) != nil || len(repos) != 1 || repos[0].ID == "" {
		t.Fatalf("GET /repos = %s, want one private repository", raw)
	}
	s.id = repos[0].ID
	s.base += "/repos/" + s.id
	return s
}

func TestAccountLoginAndLogout(t *testing.T) {
	api := startServer(t, t.TempDir())
	api.request(t, "GET", "/repos", nil, 401)
	api.request(t, "GET", "/repos/test/versions", nil, 401)
	api.request(t, "POST", "/auth/login", loginBody("missing"), 401)
	for _, invalid := range []string{`{}`, `{"username":" ","password":"x"}`, `{"username":"user","password":""}`} {
		api.request(t, "POST", "/auth/register", []byte(invalid), 400)
	}
	alice := api.register(t, "alice")
	bad := []byte(`{"username":"alice","password":"wrong-password"}`)
	api.request(t, "POST", "/auth/register", bad, 409)
	api.request(t, "POST", "/auth/login", bad, 401)
	another := api.login(t, "alice")
	if another.token == alice.token || another.id != alice.id {
		t.Fatal("login should issue a new session for the same repository")
	}
	api.token = alice.token
	api.request(t, "POST", "/auth/logout", nil, 204)
	api.request(t, "GET", "/repos", nil, 401)
	checkDenied(t, alice, strings.Repeat("a", 64), strings.Repeat("b", 32), 401)
	another.request(t, "GET", "/versions", nil, 200)
	another.request(t, "GET", "/blocks/"+strings.Repeat("0", 64), nil, 404)
}

func TestAccountExpiredSession(t *testing.T) {
	s := startRepo(t, t.TempDir())
	digest := sha256.Sum256([]byte(s.token))
	if _, err := s.store.db.Exec("UPDATE sessions SET expires_at=now() WHERE token_hash=$1", digest[:]); err != nil {
		t.Fatal(err)
	}
	checkDenied(t, s, strings.Repeat("a", 64), strings.Repeat("b", 32), 401)
	s.base = s.origin
	s.request(t, "GET", "/repos", nil, 401)
	s.login(t, "test").request(t, "GET", "/versions", nil, 200)
}

func checkDenied(t *testing.T, client testRepo, block, version string, status int) {
	t.Helper()
	unknown := client
	unknown.base = client.origin + "/repos/unknown"
	query := fmt.Sprintf(`{"block_ids":[%q]}`, block)
	commit := fmt.Sprintf(`{"info":{"id":%q,"created_at":"2026-12-25T00:00:00Z"},"block_ids":[%q],"manifest":"Aw=="}`, strings.Repeat("d", 32), block)
	for _, req := range []struct{ method, path, body string }{
		{"GET", "/encryption", ""},
		{"PUT", "/encryption", "other"},
		{"GET", "/versions", ""},
		{"GET", "/versions/" + version, ""},
		{"POST", "/blocks/missing", query},
		{"GET", "/blocks/" + block, ""},
		{"PUT", "/blocks/" + strings.Repeat("c", 64), "other"},
		{"POST", "/versions", commit},
		{"DELETE", "/versions/" + version, ""},
		{"DELETE", "/blocks/" + block, ""},
		{"DELETE", "", ""},
	} {
		got := client.request(t, req.method, req.path, []byte(req.body), status)
		if status == 404 && !bytes.Equal(got, unknown.request(t, req.method, req.path, []byte(req.body), 404)) {
			t.Fatalf("%s %s disclosed repository details", req.method, req.path)
		}
	}
}

func TestAccountRepositoryIsolation(t *testing.T) {
	dir := t.TempDir()
	api := startServer(t, dir)
	checkAccountIsolation(t, api, func() testRepo {
		api.server.Close()
		api.store.Close()
		return startServer(t, dir)
	})
}

func checkAccountIsolation(t *testing.T, api testRepo, restart func() testRepo) {
	t.Helper()
	names := []string{rand.Text(), rand.Text()}
	owners := []testRepo{api.register(t, names[0]), api.register(t, names[1])}
	if owners[0].id == owners[1].id {
		t.Fatal("two users share a repository")
	}
	// 两边故意用相同的块和版本 ID，仓库内容仍须各自独立
	block, ver := strings.Repeat("a", 64), strings.Repeat("b", 32)
	info := fmt.Sprintf(`{"id":%q,"created_at":"2026-12-25T00:00:00Z"}`, ver)
	payloads := [][]byte{{0, 1, 2}, {3, 4, 5}}
	var records []string
	for i, s := range owners {
		record := fmt.Sprintf(`{"info":%s,"block_ids":[%q],"manifest":%q}`, info, block, []string{"AAEC", "AwQF"}[i])
		records = append(records, record)
		s.request(t, "PUT", "/blocks/"+block, payloads[i], 204)
		s.request(t, "POST", "/versions", []byte(record), 204)
	}
	verify := func() {
		t.Helper()
		for i, s := range owners {
			other := owners[1-i]
			other.base = s.base
			checkDenied(t, other, block, ver, 404)
			other.token = ""
			checkDenied(t, other, block, ver, 401)
			s.checkJSON(t, "GET", "/versions", "", "["+info+"]")
			s.checkJSON(t, "GET", "/versions/"+ver, "", records[i])
			s.request(t, "GET", "/blocks/"+strings.Repeat("c", 64), nil, 404)
			if got := s.request(t, "GET", "/blocks/"+block, nil, 200); !bytes.Equal(got, payloads[i]) {
				t.Errorf("GET block for account %d = %x, want %x", i, got, payloads[i])
			}
		}
	}
	verify()
	api = restart()
	for i, name := range names {
		api.token = owners[i].token
		api.request(t, "GET", "/repos", nil, 401)
		user := api.login(t, name)
		if user.id != owners[i].id {
			t.Fatalf("repository after restart = %q, want %q", user.id, owners[i].id)
		}
		owners[i] = user
	}
	verify()
}
