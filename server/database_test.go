package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseRequired(t *testing.T) {
	dir := t.TempDir()
	for _, dsn := range []string{"", "invalid"} {
		if s, err := openStore(dir, dsn); err == nil {
			s.Close()
			t.Fatalf("openStore(%q) succeeded", dsn)
		}
	}
}

func TestDatabaseBinding(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, storeMarker)
	testStore(t, dir).Close()
	id, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(randomID()), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := openStore(dir, testDatabaseURL(t)); err == nil {
		s.Close()
		t.Fatal("missing schema created a new empty repository")
	}
	if err := os.WriteFile(path, id, 0600); err != nil {
		t.Fatal(err)
	}
	testStore(t, dir)
}

func TestRepositoryDatabaseFailure(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	block := strings.Repeat("a", 64)
	s.request(t, "PUT", "/blocks/"+block, []byte("x"), 204)
	id := randomID()
	raw := putVersion(t, s, id, block)
	next := bytes.Replace(raw, []byte(id), []byte(randomID()), 1)
	// 保留读权限，只拒绝后续写入。
	if _, err := s.store.db.Exec("ALTER TABLE versions ADD CONSTRAINT reject_write CHECK (false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	s.request(t, "POST", "/versions", next, 500)
	s.request(t, "DELETE", "/versions/"+id, nil, 500)
	s.checkJSON(t, "GET", "/versions/"+id, "", string(raw))
	if _, err := s.store.db.Exec("ALTER TABLE versions DROP CONSTRAINT reject_write"); err != nil {
		t.Fatal(err)
	}
	s.request(t, "POST", "/versions", next, 204)
	s.checkJSON(t, "GET", "/versions/"+id, "", string(raw))
	if err := s.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	s.request(t, "GET", "/versions", nil, 500)
	s.base = s.origin
	s.request(t, "GET", "/healthz", nil, 503)
}

func TestRepositoryHead(t *testing.T) {
	s := startRepo(t, t.TempDir())
	s.request(t, "HEAD", "/versions", nil, 200)
	s.token = ""
	s.request(t, "HEAD", "/versions", nil, 401)
	s.base = s.origin
	s.request(t, "HEAD", "/healthz", nil, 200)
}
