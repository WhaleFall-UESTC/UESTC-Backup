package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
)

// 配置目录是空的，没有任何任务和运行记录；从备份位置打开有两版的仓库，
// 切换版本浏览、校验，再按选择还原
func TestRepositoryBindingBrowseVerifyRestore(t *testing.T) {
	config := t.TempDir()
	t.Setenv("APPDATA", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	app := &App{ctx: context.Background()}
	src := t.TempDir()
	note := filepath.Join(src, "笔记.txt")
	doc := filepath.Join(src, "docs", "a.txt")
	if err := os.MkdirAll(filepath.Dir(doc), 0700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	local, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	backupVersion := func(noteText, docText string) {
		t.Helper()
		if noteText != "" {
			if err := os.WriteFile(note, []byte(noteText), 0600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(note); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(doc, []byte(docText), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.BackupRepository(context.Background(), local, src, backup.PackOptions{Password: "password"}); err != nil {
			t.Fatal(err)
		}
	}
	backupVersion("第一版笔记", "a-one")
	backupVersion("", "a-two")

	opened := app.OpenLocalRepository(dir)
	if opened.Code != 0 || opened.Path != dir || len(opened.Versions) != 2 {
		t.Fatalf("OpenLocalRepository() = %+v, want two versions", opened)
	}
	newer, older := string(opened.Versions[0].ID), string(opened.Versions[1].ID)
	for _, tc := range []struct{ version, note string }{{older, "第一版笔记"}, {newer, ""}} {
		browsed := app.BrowseRepository(dir, tc.version, "password")
		if browsed.Code != 0 {
			t.Fatalf("BrowseRepository(version %s) = %+v, want success", tc.version, browsed)
		}
		var noteSize int64
		for _, r := range browsed.Records {
			if r.Path == "笔记.txt" {
				noteSize = r.Size
			}
		}
		if noteSize != int64(len(tc.note)) {
			t.Errorf("version %s lists 笔记.txt with size %d, want %d", tc.version, noteSize, len(tc.note))
		}
	}
	if got := app.BrowseRepository(dir, older, "wrong"); got.Code != int(errs.WrongPassword) {
		t.Errorf("BrowseRepository(wrong password) = %+v, want code %d", got, errs.WrongPassword)
	}

	job := app.StartRepositoryVerify(dir, older, "password")
	if job.Code != 0 || job.JobID == "" {
		t.Fatalf("StartRepositoryVerify() = %+v, want a job", job)
	}
	if s := waitJob(t, job.JobID); s.State != manager.StateDone || s.Result.Files != 2 {
		t.Fatalf("verify = %+v, result %+v, want done with 2 files", s, s.Result)
	}

	noteOnly := t.TempDir()
	job = app.StartRepositoryRestore(dir, older, manager.RepositoryRestoreOptions{Dst: noteOnly, Password: "password", Only: []string{"笔记.txt"}})
	if job.Code != 0 {
		t.Fatalf("StartRepositoryRestore(笔记.txt) = %+v, want a job", job)
	}
	if s := waitJob(t, job.JobID); s.State != manager.StateDone || s.Result.Files != 1 {
		t.Fatalf("restore 笔记.txt = %+v, result %+v, want done with 1 file", s, s.Result)
	}
	if got, err := os.ReadFile(filepath.Join(noteOnly, "笔记.txt")); err != nil || string(got) != "第一版笔记" {
		t.Errorf("笔记.txt = %q, %v, want %q", got, err, "第一版笔记")
	}

	job = app.StartRepositoryRestore(dir, older, manager.RepositoryRestoreOptions{Dst: t.TempDir(), Password: "password"})
	if s := waitJob(t, job.JobID); s.State != manager.StateDone || s.Result.Files != 2 {
		t.Fatalf("restore the whole version = %+v, result %+v, want done with 2 files", s, s.Result)
	}
	if list, err := manager.ListTasks(); err != nil || len(list) != 0 {
		t.Errorf("ListTasks() = %v, %v, want no tasks after restoring from the repository", list, err)
	}
}

// waitJob 等作业结束，返回最后的快照
func waitJob(t *testing.T, id string) manager.Snapshot {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		s, err := manager.GetJob(id)
		if err != nil {
			t.Fatalf("GetJob(%s) error = %v", id, err)
		}
		if s.State != manager.StateRunning {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s is still running after 30s", id)
	return manager.Snapshot{}
}
