package manager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
)

// 没有任何任务时，凭仓库路径、版本和口令就能浏览、校验，并按选择还原
func TestRepositoryJobsRunWithoutTasks(t *testing.T) {
	useTempConfig(t)
	src := t.TempDir()
	for name, data := range map[string]string{"笔记.txt": "笔记", "docs/a.txt": "a"} {
		path := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	local, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backup.BackupRepository(context.Background(), local, src, backup.PackOptions{Password: "password"}); err != nil {
		t.Fatal(err)
	}
	versions, err := local.ListVersions(context.Background())
	if err != nil || len(versions) != 1 {
		t.Fatalf("ListVersions() = %v, %v, want one version", versions, err)
	}
	id := versions[0].ID

	if records, err := BrowseRepository(dir, id, "wrong"); !errors.Is(err, errs.ErrWrongPassword) || records != nil {
		t.Fatalf("BrowseRepository(wrong password) = %v, %v, want wrong password", records, err)
	}
	records, err := BrowseRepository(dir, id, "password")
	if err != nil || len(records) != 3 {
		t.Fatalf("BrowseRepository() = %v, %v, want three records", records, err)
	}

	job, err := StartRepositoryVerify(dir, id, "wrong")
	if err != nil {
		t.Fatalf("StartRepositoryVerify(wrong password) error = %v", err)
	}
	if s := waitState(t, job); s.Kind != KindVerify || s.State != StateFailed || s.Result.Code != int(errs.WrongPassword) {
		t.Fatalf("verify with wrong password = %+v, result %+v", s, s.Result)
	}
	job, err = StartRepositoryVerify(dir, id, "password")
	if err != nil {
		t.Fatalf("StartRepositoryVerify() error = %v", err)
	}
	if s := waitState(t, job); s.Kind != KindVerify || s.State != StateDone || s.Result.Files != 2 || s.Result.Bytes != int64(len("笔记")+len("a")) {
		t.Fatalf("verify = %+v, result %+v", s, s.Result)
	}

	dst := t.TempDir()
	opts := RepositoryRestoreOptions{Dst: dst, Password: "password", Conflict: int(backup.ConflictSkip), Only: []string{"docs"}}
	job, err = StartRepositoryRestore(dir, id, opts)
	if err != nil {
		t.Fatalf("StartRepositoryRestore() error = %v", err)
	}
	if s := waitState(t, job); s.Kind != KindRestore || s.State != StateDone || s.Result.Files != 1 || s.Result.Bytes != 1 {
		t.Fatalf("restore docs = %+v, result %+v", s, s.Result)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "docs", "a.txt")); err != nil || string(got) != "a" {
		t.Errorf("docs/a.txt = %q, %v, want %q", got, err, "a")
	}
	if _, err := os.Stat(filepath.Join(dst, "笔记.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("笔记.txt exists after restoring docs only: %v", err)
	}

	if _, err := StartRepositoryRestore(dir, id, RepositoryRestoreOptions{Dst: t.TempDir()}); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("StartRepositoryRestore(no password) error = %v, want InvalidArgument", err)
	}
}
