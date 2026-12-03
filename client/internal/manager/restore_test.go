package manager

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"client/internal/backup"
)

// 还原作业把选择路径传给引擎，结果只数真正还原的文件
func TestRestoreJobRestoresSelectedPaths(t *testing.T) {
	src := t.TempDir()
	selected := filepath.Join(src, "docs", "sub", "deep", "d.txt")
	if err := os.MkdirAll(filepath.Dir(selected), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(selected, []byte("selected"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "other.txt"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, task := startBackup(t, src, "")
	if s := waitState(t, id); s.State != StateDone {
		t.Fatalf("backup State = %q, want %q", s.State, StateDone)
	}

	dst := t.TempDir()
	id, err := StartRestore(task.Destination, dst, "", backup.ConflictFail, []string{"docs/sub/deep/d.txt"})
	if err != nil {
		t.Fatalf("StartRestore() error = %v", err)
	}
	s := waitState(t, id)
	if s.State != StateDone || s.Result == nil || s.Result.Files != 1 {
		t.Fatalf("restore State = %q, Result = %+v, want done with 1 file", s.State, s.Result)
	}
	if len(s.Result.Unsupported) != 0 {
		t.Errorf("Unsupported = %v, want none", s.Result.Unsupported)
	}
	if s.Result.Bytes != int64(len("selected")) {
		t.Errorf("Bytes = %d, want %d", s.Result.Bytes, len("selected"))
	}
	if got, err := os.ReadFile(filepath.Join(dst, "docs", "sub", "deep", "d.txt")); err != nil || string(got) != "selected" {
		t.Errorf("selected file = %q, %v, want %q", got, err, "selected")
	}
	if _, err := os.Stat(filepath.Join(dst, "other.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unselected file exists after restore: %v", err)
	}
}

// 归档里有、但引擎还原不了的记录要出现在作业结果里
func TestRestoreJobReportsUnsupported(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "links.dbkp")
	entries := []backup.Entry{
		{Path: "link", Kind: backup.KindSymlink, Size: 5},
		{Path: "a.txt", Kind: backup.KindFile, Size: 5},
	}
	if _, err := backup.Pack(context.Background(), archive, src, entries, backup.PackOptions{}); err != nil {
		t.Fatalf("Pack() error = %v", err)
	}

	id, err := StartRestore(archive, t.TempDir(), "", backup.ConflictFail, nil)
	if err != nil {
		t.Fatalf("StartRestore() error = %v", err)
	}
	s := waitState(t, id)
	if s.State != StateDone || s.Result == nil {
		t.Fatalf("restore State = %q, Result = %+v, want done", s.State, s.Result)
	}
	if len(s.Result.Unsupported) != 1 || s.Result.Unsupported[0] != "link" {
		t.Errorf("Unsupported = %v, want [link]", s.Result.Unsupported)
	}
}
