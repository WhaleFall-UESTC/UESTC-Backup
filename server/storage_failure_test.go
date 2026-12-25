package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
)

func TestRepositoryInsufficientStorage(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	id := strings.Repeat("b", 64)
	path := "/blocks/" + id
	for _, cause := range []error{syscall.ENOSPC, syscall.EDQUOT} {
		// 在临时文件已写入一部分后，让复制操作返回磁盘错误
		full := &os.PathError{Op: "write", Path: dir, Err: cause}
		body := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(full))
		r := httptest.NewRequest(http.MethodPut, s.base+path, body)
		r.Header.Set("Authorization", "Bearer "+s.token)
		w := httptest.NewRecorder()
		s.server.Config.Handler.ServeHTTP(w, r)
		if w.Code != http.StatusInsufficientStorage || strings.Contains(w.Body.String(), dir) {
			t.Errorf("PUT on %v = %d %q, want 507 without storage path", cause, w.Code, w.Body)
		}
		entries, err := os.ReadDir(filepath.Join(dir, "repo-"+s.id, "blocks"))
		if err != nil || len(entries) != 0 {
			t.Fatalf("blocks after %v = %v, %v, want no partial files", cause, entries, err)
		}
	}
	s.request(t, "PUT", path, []byte("complete"), 204)
	if got := s.request(t, "GET", path, nil, 200); string(got) != "complete" {
		t.Fatalf("GET after retry = %q, want complete", got)
	}
}
