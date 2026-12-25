package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrationRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts", strings.Repeat("a", 64)+".json")
	writeLegacy(t, path, []byte("{"))
	dsn := testDatabaseURL(t)
	if s, err := openStore(dir, dsn); err == nil {
		s.Close()
		t.Fatal("openStore(corrupt account) succeeded")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s := testStore(t, dir)
	if err := s.register(t.Context(), "alice", "pass"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	writeLegacy(t, path, []byte("{"))
	s = testStore(t, dir)
	if _, err := s.authenticate(t.Context(), "alice", "pass"); err != nil {
		t.Fatal(err)
	}
}

func testDatabaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	return url
}

func testStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := openStore(dir, testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func writeLegacy(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func legacyAccount(t *testing.T, dir string) string {
	t.Helper()
	a := account{Repo: randomID(), Salt: make([]byte, 16)}
	hash, err := passwordHash(testSecret+"alice", a.Salt)
	if err != nil {
		t.Fatal(err)
	}
	a.Hash = hash
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	writeLegacy(t, filepath.Join(dir, "accounts", accountKey("alice")+".json"), raw)
	return filepath.Join(dir, "repo-"+a.Repo)
}

func TestMigrationRejectsInconsistentVersion(t *testing.T) {
	dir := t.TempDir()
	path := legacyAccount(t, dir)
	block := strings.Repeat("a", 64)
	data := filepath.Join(path, "blocks", block)
	writeLegacy(t, data, []byte("data"))
	versions := filepath.Join(path, "versions")
	id := randomID()
	v := version{Info: versionInfo{ID: id, CreatedAt: time.Now()}, BlockIDs: []string{block}, Manifest: []byte("sealed")}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	writeLegacy(t, filepath.Join(versions, id+".deleted"), raw)
	bad := filepath.Join(versions, randomID()+".json")
	writeLegacy(t, bad, raw)
	if s, err := openStore(dir, testDatabaseURL(t)); err == nil {
		s.Close()
		t.Fatal("accepted mismatched version ID")
	}
	if _, err := os.Stat(filepath.Join(dir, storeMarker)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("failed import published marker")
	}
	if b, err := os.ReadFile(data); err != nil || string(b) != "data" {
		t.Fatal("removed uncertain block")
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	startServer(t, dir).login(t, "alice").request(t, "DELETE", "/versions/"+id, nil, 204)
}
