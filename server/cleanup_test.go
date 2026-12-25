//go:build linux || darwin

package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func claimData(t *testing.T, dir string) *os.File {
	t.Helper()
	lock, err := prepareStorage(dir)
	if err != nil || lock == nil {
		t.Fatalf("prepareStorage() = %v, %v, want exclusive access", lock, err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	return lock
}

func TestRepositoryDelayedCleanup(t *testing.T) {
	dir := t.TempDir()
	lock := claimData(t, dir)
	s := startRepo(t, dir)
	shared, old, reused, inFlight := strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("3", 64), strings.Repeat("4", 64)
	for _, id := range []string{shared, old, reused} {
		s.request(t, "PUT", "/blocks/"+id, []byte(id), 204)
	}
	first := strings.Repeat("a", 32)
	putVersion(t, s, first, shared, old, reused)
	putVersion(t, s, strings.Repeat("b", 32), shared)
	s.checkJSON(t, "POST", "/blocks/missing", `{"block_ids":["`+reused+`"]}`, `{"missing":[]}`)

	reader, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	req, err := http.NewRequestWithContext(t.Context(), "PUT", s.base+"/blocks/"+inFlight, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	done := make(chan int, 1)
	go func() {
		resp, err := s.client.Do(req)
		if err != nil {
			done <- 0
			return
		}
		_ = resp.Body.Close()
		done <- resp.StatusCode
	}()
	if _, err := writer.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}
	s.request(t, "DELETE", "/versions/"+first, nil, 204)
	if other, err := prepareStorage(dir); err == nil {
		if other != nil {
			_ = other.Close()
		}
		t.Fatal("a second service acquired a busy data directory")
	}
	s.request(t, "GET", "/blocks/"+old, nil, 200)
	s.request(t, "GET", "/blocks/"+reused, nil, 200)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 204 {
		t.Fatalf("PUT = %d, want 204", code)
	}
	putVersion(t, s, strings.Repeat("c", 32), reused, inFlight)
	s.server.Close()
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	claimData(t, dir)
	s = startServer(t, dir).login(t, "test")
	s.request(t, "GET", "/blocks/"+old, nil, 404)
	for _, id := range []string{shared, reused, inFlight} {
		s.request(t, "GET", "/blocks/"+id, nil, 200)
	}
	s.request(t, "DELETE", "/versions/"+first, nil, 204)
	s.request(t, "GET", "/versions/"+first, nil, 404)
}

func TestRepositoryCleanupKeepsUncertainReferences(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	id, block := strings.Repeat("d", 32), strings.Repeat("8", 64)
	s.request(t, "PUT", "/blocks/"+block, []byte("data"), 204)
	putVersion(t, s, id, block)
	s.request(t, "DELETE", "/versions/"+id, nil, 204)
	s.server.Close()
	path := filepath.Join(dir, "repo-"+s.id, "versions", strings.Repeat("b", 32)+".json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	claimData(t, dir)
	if data, err := os.ReadFile(filepath.Join(dir, "repo-"+s.id, "blocks", block)); err != nil || string(data) != "data" {
		t.Fatal("uncertain block was removed")
	}
}
