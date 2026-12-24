package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testRepo struct {
	*httptest.Server
	base string
}

func startRepo(t *testing.T, dir string) testRepo {
	t.Helper()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(newRouter(store))
	t.Cleanup(srv.Close)
	return testRepo{srv, srv.URL + "/repos/test"}
}

func (s testRepo) request(t *testing.T, method, path string, data []byte, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s %s = %d, %.120q, %v, want %d", method, path, resp.StatusCode, b, err, status)
	}
	return b
}

func (s testRepo) checkJSON(t *testing.T, method, path, data, want string) {
	t.Helper()
	got := s.request(t, method, path, []byte(data), 200)
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("%s %s = %s, want %s", method, path, got, want)
	}
}

func TestRepositoryBlocks(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	a, b := strings.Repeat("1", 64), strings.Repeat("2", 64)
	query := fmt.Sprintf(`{"block_ids":[%q,%q,%q]}`, b, a, b)
	missing := fmt.Sprintf(`{"missing":[%q,%q]}`, a, b)
	s.checkJSON(t, "POST", "/blocks/missing", query, missing)
	for _, id := range []string{a, b} {
		path := "/blocks/" + id
		data := []byte{0xff, 0, id[0]}
		s.request(t, "PUT", path, data, 204)
		s.request(t, "PUT", path, []byte("retry"), 204)
		if got := s.request(t, "GET", path, nil, 200); !bytes.Equal(got, data) {
			t.Errorf("GET %s = %x, want %x", path, got, data)
		}
	}
	s.checkJSON(t, "POST", "/blocks/missing", query, `{"missing":[]}`)
	files, err := os.ReadDir(filepath.Join(dir, "repo-test", "blocks"))
	if err != nil || len(files) != 2 || files[0].Name() != a || files[1].Name() != b {
		t.Fatalf("ReadDir(blocks) = %v, %v, want only %s and %s", files, err, a, b)
	}
	s.base = s.URL + "/repos/other"
	s.checkJSON(t, "POST", "/blocks/missing", query, missing)
	s.request(t, "GET", "/blocks/"+a, nil, 404)
}
