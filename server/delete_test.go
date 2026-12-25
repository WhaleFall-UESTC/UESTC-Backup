package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func putVersion(t *testing.T, s testRepo, id string, blocks ...string) []byte {
	t.Helper()
	v := version{
		Info:     versionInfo{ID: id, CreatedAt: time.Now().UTC()},
		BlockIDs: blocks, Manifest: []byte("sealed"),
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	s.request(t, "POST", "/versions", raw, 204)
	return raw
}

func TestRepositoryDeleteVersion(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	first, second := strings.Repeat("1", 32), strings.Repeat("2", 32)
	shared, old := strings.Repeat("b", 64), strings.Repeat("a", 64)
	for _, block := range []string{old, shared} {
		s.request(t, "PUT", "/blocks/"+block, []byte(block), 204)
	}
	record := putVersion(t, s, first, old, shared)
	putVersion(t, s, second, shared)
	path := "/versions/" + first
	other := s.register(t, "other")
	other.base = s.base
	other.request(t, "DELETE", path, nil, 404)
	other.token = ""
	other.request(t, "DELETE", path, nil, 401)
	s.request(t, "DELETE", "/versions/..%2fother", nil, 400)
	s.request(t, "DELETE", "/versions/"+strings.Repeat("9", 32), nil, 404)
	s.request(t, "DELETE", path, []byte(second), 400)
	s.request(t, "GET", path, nil, 200)
	s.request(t, "DELETE", path, nil, 204)
	s.request(t, "DELETE", path, nil, 204)
	s.request(t, "GET", path, nil, 404)
	s.request(t, "POST", "/versions", record, 409)
	s.request(t, "GET", "/versions/"+second, nil, 200)
	s.request(t, "GET", "/blocks/"+old, nil, 200)
	s.request(t, "GET", "/blocks/"+shared, nil, 200)
	s.server.Close()
	s.store.Close()
	s = startServer(t, dir).login(t, "test")
	s.request(t, "DELETE", path, nil, 204)
	s.request(t, "GET", path, nil, 404)
	s.request(t, "GET", "/versions/"+second, nil, 200)
	s.request(t, "DELETE", "/versions/"+second, nil, 204)
	s.checkJSON(t, "GET", "/versions", "", "[]")
}

func TestRepositoryDeleteRequiresMatchingRecord(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	id, block := strings.Repeat("d", 32), strings.Repeat("e", 64)
	s.request(t, "PUT", "/blocks/"+block, []byte("shared"), 204)
	raw := putVersion(t, s, id, block)
	path := filepath.Join(dir, "repo-"+s.id, "versions", id+".json")
	bad := strings.Replace(string(raw), id, strings.Repeat("c", 32), 1)
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	s.request(t, "DELETE", "/versions/"+id, nil, 500)
	if got, err := os.ReadFile(path); err != nil || string(got) != bad {
		t.Fatal("mismatched version was changed")
	}
	s.request(t, "GET", "/blocks/"+block, nil, 200)
}

func TestRepositoryConcurrentDeleteAndCommitRetry(t *testing.T) {
	s := startRepo(t, t.TempDir())
	id, block := strings.Repeat("a", 32), strings.Repeat("b", 64)
	s.request(t, "PUT", "/blocks/"+block, []byte("shared"), 204)
	raw := putVersion(t, s, id, block)
	kept := strings.Repeat("c", 32)
	putVersion(t, s, kept, block)
	s.request(t, "GET", "/versions/"+id, nil, 200)
	t.Run("requests", func(t *testing.T) {
		for range 6 {
			t.Run("delete", func(t *testing.T) {
				t.Parallel()
				s.request(t, "DELETE", "/versions/"+id, nil, 204)
			})
			t.Run("list", func(t *testing.T) {
				t.Parallel()
				s.request(t, "GET", "/versions", nil, 200)
			})
			t.Run("retry", func(t *testing.T) {
				t.Parallel()
				req, err := http.NewRequestWithContext(t.Context(), "POST", s.base+"/versions", bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+s.token)
				resp, err := s.client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != 204 && resp.StatusCode != 409 {
					t.Errorf("retry status = %d, want 204 before deletion or 409 after", resp.StatusCode)
				}
			})
		}
	})
	s.request(t, "GET", "/versions/"+id, nil, 404)
	s.request(t, "GET", "/versions/"+kept, nil, 200)
	s.request(t, "GET", "/blocks/"+block, nil, 200)
}
