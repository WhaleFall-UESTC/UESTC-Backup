package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func loginBody(name string) []byte {
	return []byte(fmt.Sprintf(`{"username":%q,"password":"test-password-%s"}`, name, name))
}

func (s testRepo) register(t *testing.T, name string) testRepo {
	t.Helper()
	s.base, s.token = s.URL, ""
	s.request(t, "POST", "/auth/register", loginBody(name), 201)
	return s.login(t, name)
}

func (s testRepo) login(t *testing.T, name string) testRepo {
	t.Helper()
	s.base, s.token = s.URL, ""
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
	s.store.mu.Lock()
	record := s.store.sessions[s.token]
	record.expires = time.Now().Add(-time.Second)
	s.store.sessions[s.token] = record
	s.store.mu.Unlock()
	checkDenied(t, s, strings.Repeat("a", 64), strings.Repeat("b", 32), 401)
	s.base = s.URL
	s.request(t, "GET", "/repos", nil, 401)
	s.login(t, "test").request(t, "GET", "/versions", nil, 200)
}

func checkDenied(t *testing.T, client testRepo, block, version string, status int) {
	t.Helper()
	unknown := client
	unknown.base = client.URL + "/repos/unknown"
	query := fmt.Sprintf(`{"block_ids":[%q]}`, block)
	commit := fmt.Sprintf(`{"info":{"id":%q,"created_at":"2026-12-25T00:00:00Z"},"block_ids":[%q],"manifest":"Aw=="}`, strings.Repeat("d", 32), block)
	for _, req := range []struct{ method, path, body string }{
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
