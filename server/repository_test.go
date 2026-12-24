package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testRepo struct {
	server          *httptest.Server
	client          *http.Client
	origin          string
	base, token, id string
	store           *Store
}

func startServer(t *testing.T, dir string) testRepo {
	t.Helper()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(newRouter(store))
	t.Cleanup(srv.Close)
	return testRepo{server: srv, client: srv.Client(), origin: srv.URL, base: srv.URL, store: store}
}

func startRepo(t *testing.T, dir string) testRepo {
	t.Helper()
	return startServer(t, dir).register(t, "test")
}

func (s testRepo) request(t *testing.T, method, path string, data []byte, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s %s = %d, %v, want %d", method, path, resp.StatusCode, err, status)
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
	files, err := os.ReadDir(filepath.Join(dir, "repo-"+s.id, "blocks"))
	if err != nil || len(files) != 2 || files[0].Name() != a || files[1].Name() != b {
		t.Fatalf("ReadDir(blocks) = %v, %v, want only %s and %s", files, err, a, b)
	}
	s = s.register(t, "other")
	s.checkJSON(t, "POST", "/blocks/missing", query, missing)
	s.request(t, "GET", "/blocks/"+a, nil, 404)
}

// 比实际写出的字节多声明一个字节，即使已有完整 JSON 也不能当作成功上传
func (s testRepo) interrupt(t *testing.T, method, path string, data []byte) {
	t.Helper()
	addr := s.server.Listener.Addr()
	conn, err := net.DialTCP("tcp", nil, addr.(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "%s /repos/%s%s HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", method, s.id, path, s.token, len(data)+1, data); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	reply, err := io.ReadAll(conn)
	if err != nil || !bytes.HasPrefix(reply, []byte("HTTP/1.1 400")) {
		t.Fatalf("interrupted %s %s = %q, %v, want 400", method, path, reply, err)
	}
}

func TestRepositoryInterruptedUpload(t *testing.T) {
	s := startRepo(t, t.TempDir())
	path := "/blocks/" + strings.Repeat("1", 64)
	s.interrupt(t, "PUT", path, []byte("part"))
	s.request(t, "GET", path, nil, 404)
	s.request(t, "PUT", path, []byte("complete"), 204)
	if got := s.request(t, "GET", path, nil, 200); string(got) != "complete" {
		t.Fatalf("GET after retry = %q, want complete", got)
	}
}

func TestRepositoryFirstVersion(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	a, b := fmt.Sprintf("%x", sha256.Sum256([]byte("A"))), fmt.Sprintf("%x", sha256.Sum256([]byte("B")))
	first, second := []byte{0x00, 0xff, 1}, []byte{0xfe, 0, 2}
	id := strings.Repeat("a", 32)
	info := fmt.Sprintf(`{"id":%q,"created_at":"2026-12-25T00:00:00Z"}`, id)
	version := fmt.Sprintf(`{"info":%s,"block_ids":[%q,%q],"manifest":"AP8B/g=="}`, info, a, b)
	path := "/versions/" + id
	s.request(t, "PUT", "/blocks/"+a, first, 204)
	s.request(t, "POST", "/versions", []byte(version), 409)
	s.checkJSON(t, "GET", "/versions", "", "[]")
	s.request(t, "GET", path, nil, 404)
	s.request(t, "PUT", "/blocks/"+b, second, 204)
	s.interrupt(t, "POST", "/versions", []byte(version))
	s.checkJSON(t, "GET", "/versions", "", "[]")
	s.request(t, "GET", path, nil, 404)
	s.request(t, "POST", "/versions", []byte(version), 204)
	retry := strings.Replace(version, fmt.Sprintf("%q,%q", a, b), fmt.Sprintf("%q,%q,%q", b, a, b), 1)
	s.request(t, "POST", "/versions", []byte(retry), 204)
	s.server.Close()

	s = startServer(t, dir).login(t, "test")
	s.checkJSON(t, "GET", "/versions", "", "["+info+"]")
	s.request(t, "POST", "/versions", []byte(version), 204)
	conflict := strings.Replace(version, "AP8B/g==", "YmFk", 1)
	s.request(t, "POST", "/versions", []byte(conflict), 409)
	failed := strings.NewReplacer(id, strings.Repeat("b", 32), a, strings.Repeat("c", 64)).Replace(version)
	s.request(t, "POST", "/versions", []byte(failed), 409)
	s.checkJSON(t, "GET", "/versions", "", "["+info+"]")
	s.checkJSON(t, "GET", path, "", version)
	for block, data := range map[string][]byte{a: first, b: second} {
		if got := s.request(t, "GET", "/blocks/"+block, nil, 200); !bytes.Equal(got, data) {
			t.Errorf("GET %s = %x, want %x", block, got, data)
		}
	}
	s = s.register(t, "other")
	s.checkJSON(t, "GET", "/versions", "", "[]")
	s.request(t, "GET", path, nil, 404)
	s.request(t, "POST", "/versions", []byte(version), 409)
}
