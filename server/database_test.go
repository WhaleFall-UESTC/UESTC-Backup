package main

import (
	"os"
	"path/filepath"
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

func TestRepositoryHead(t *testing.T) {
	s := startRepo(t, t.TempDir())
	s.request(t, "HEAD", "/versions", nil, 200)
	s.token = ""
	s.request(t, "HEAD", "/versions", nil, 401)
	s.base = s.origin
	s.request(t, "HEAD", "/healthz", nil, 200)
}
