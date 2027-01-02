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
	// 损坏的旧账号文件应使第一次迁移失败，修复后仍能从头导入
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
	// 迁移成功后再放回坏文件，重启必须直接读数据库，不能重复导入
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

func TestMigrateRepository(t *testing.T) {
	dir := t.TempDir()
	path := legacyAccount(t, dir)
	writeLegacy(t, filepath.Join(path, ".encryption"), []byte("opaque"))
	shared, orphan := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, id := range []string{shared, orphan} {
		writeLegacy(t, filepath.Join(path, "blocks", id), []byte(id))
	}
	versions := filepath.Join(path, "versions")
	live, deleted, empty := randomID(), randomID(), randomID()
	record := func(id string, blocks ...string) []byte {
		v := version{Info: versionInfo{ID: id, CreatedAt: time.Unix(1710000000, 987654321).UTC()}, BlockIDs: blocks, Manifest: []byte("sealed")}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw := record(live, shared)
	writeLegacy(t, filepath.Join(versions, live+".json"), raw)
	writeLegacy(t, filepath.Join(versions, deleted+".deleted"), record(deleted, shared, orphan))
	writeLegacy(t, filepath.Join(versions, empty+".deleted"), nil)
	writeLegacy(t, filepath.Join(versions, ".pending-interrupted"), []byte("{"))
	api := startServer(t, dir).login(t, "alice")
	api.checkJSON(t, "GET", "/versions/"+live, "", string(raw))
	api.request(t, "POST", "/versions", raw, 204)
	if got := api.request(t, "GET", "/encryption", nil, 200); string(got) != "opaque" {
		t.Fatal("lost encryption parameters")
	}
	api.request(t, "GET", "/blocks/"+shared, nil, 200)
	if api.store.lock != nil {
		api.request(t, "GET", "/blocks/"+orphan, nil, 404)
	}
	for _, id := range []string{deleted, empty} {
		api.request(t, "POST", "/versions", record(id, shared), 409)
		api.request(t, "DELETE", "/versions/"+id, nil, 204)
	}
	api.request(t, "DELETE", "/versions/"+live, nil, 204)
	api.server.Close()
	api.store.Close()
	api = startServer(t, dir).login(t, "alice")
	api.checkJSON(t, "GET", "/versions", "", "[]")
	api.request(t, "POST", "/versions", raw, 409)
	if _, err := os.Stat(filepath.Join(versions, live+".json")); err != nil {
		t.Fatal(err)
	}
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
