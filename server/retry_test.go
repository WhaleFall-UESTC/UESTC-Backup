package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryConcurrentRetry(t *testing.T) {
	s := startRepo(t, t.TempDir())
	id := strings.Repeat("a", 64)
	path := "/blocks/" + id
	info := fmt.Sprintf(`{"id":%q,"created_at":"2026-12-25T00:00:00Z"}`, id[:32])
	v := []byte(fmt.Sprintf(`{"info":%s,"block_ids":[%q],"manifest":"AAE="}`, info, id))
	// 每个请求用不同的字节填满同一块。最后可以读到其中任何一份，但不能把两份内容拼在一起
	t.Run("writers", func(t *testing.T) {
		for i := range 8 {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				s.request(t, "PUT", path, bytes.Repeat([]byte{byte(i)}, 65536), 204)
				s.request(t, "POST", "/versions", v, 204)
			})
		}
	})
	s.checkJSON(t, "GET", "/versions", "", "["+info+"]")
	data := s.request(t, "GET", path, nil, 200)
	if len(data) != 65536 || data[0] >= 8 || !bytes.Equal(data, bytes.Repeat(data[:1], 65536)) {
		t.Fatalf("GET %s = %d bytes, want a single complete upload", path, len(data))
	}
}

func TestRepositoryRejectsInvalidData(t *testing.T) {
	s := startRepo(t, t.TempDir())
	id := strings.Repeat("a", 64)
	path := "/blocks/" + id
	s.request(t, "PUT", "/blocks/..%2fother", []byte("bad"), 400)
	s.request(t, "PUT", path, nil, 400)
	s.request(t, "PUT", path, make([]byte, (5<<20)+1), 413)
	s.request(t, "GET", path, nil, 404)
	s.request(t, "POST", "/blocks/missing", []byte(`{"block_ids":["bad"]}`), 400)
	s.request(t, "GET", "/versions/invalid", nil, 400)
	for _, bad := range []string{`{}`, `null`, `{} {}`, `{"manifest":"!"}`} {
		s.request(t, "POST", "/versions", []byte(bad), 400)
	}
	s.checkJSON(t, "GET", "/versions", "", "[]")
	s.base = s.origin + "/repos/..%2Ftest"
	s.request(t, "PUT", path, []byte("data"), 400)
}

func TestRepositoryUnusableBlock(t *testing.T) {
	dir := t.TempDir()
	s := startRepo(t, dir)
	id := strings.Repeat("e", 64)
	if err := os.MkdirAll(filepath.Join(dir, "repo-"+s.id, "blocks", id), 0700); err != nil {
		t.Fatal(err)
	}
	version := fmt.Sprintf(`{"info":{"id":%q,"created_at":"2026-12-25T00:00:00Z"},"block_ids":[%q],"manifest":"AAE="}`, id[:32], id)
	s.request(t, "POST", "/versions", []byte(version), 500)
	s.checkJSON(t, "GET", "/versions", "", "[]")
	s.request(t, "PUT", "/blocks/"+id, []byte("retry"), 500)
}

func TestRepositoryVersionOrder(t *testing.T) {
	s := startRepo(t, t.TempDir())
	var infos []string
	for _, id := range []string{"c", "b", "a"} {
		date := "25"
		if id == "c" {
			date = "24"
		}
		info := fmt.Sprintf(`{"id":%q,"created_at":"2026-12-%sT00:00:00Z"}`, strings.Repeat(id, 32), date)
		v := fmt.Sprintf(`{"info":%s,"block_ids":[],"manifest":"AQ=="}`, info)
		s.request(t, "POST", "/versions", []byte(v), 204)
		infos = append(infos, info)
	}
	s.checkJSON(t, "GET", "/versions", "", "["+infos[2]+","+infos[1]+","+infos[0]+"]")
}
