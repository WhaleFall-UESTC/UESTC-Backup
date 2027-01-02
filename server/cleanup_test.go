//go:build linux || darwin

package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRepositoryDelayedCleanup(t *testing.T) {
	dir := t.TempDir()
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
	// 新备份已确认 reused 存在，却还没提交引用它的清单。此时删除第一版不能立即删块
	s.request(t, "DELETE", "/versions/"+first, nil, 204)
	if other, err := lockStorage(dir); err == nil {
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
	// 提交新版本后再重启，只有 old 没有被任何保留版本使用
	putVersion(t, s, strings.Repeat("c", 32), reused, inFlight)
	s.server.Close()
	s.store.Close()

	s = startServer(t, dir).login(t, "test")
	s.request(t, "GET", "/blocks/"+old, nil, 404)
	for _, id := range []string{shared, reused, inFlight} {
		s.request(t, "GET", "/blocks/"+id, nil, 200)
	}
	s.request(t, "DELETE", "/versions/"+first, nil, 204)
	s.request(t, "GET", "/versions/"+first, nil, 404)
}
