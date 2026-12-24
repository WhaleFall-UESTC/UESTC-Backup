package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestRepositoryBindingDeleteAfterTaskRemoval(t *testing.T) {
	config := t.TempDir()
	t.Setenv("APPDATA", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	app := &App{ctx: context.Background()}
	task := createRepositoryTaskWithVersions(t)
	dir := task.Destination
	if got := app.DeleteTask(task.Name, false); got.Code != 0 {
		t.Fatalf("DeleteTask = %+v", got)
	}
	opened := app.OpenLocalRepository(dir)
	if opened.Code != 0 || len(opened.Versions) != 2 {
		t.Fatalf("OpenLocalRepository = %+v, want two versions", opened)
	}
	older, newer := opened.Versions[1].ID, opened.Versions[0].ID
	if got := app.DeleteRepositoryVersion(dir, string(older), "wrong"); got.Code != int(errs.WrongPassword) {
		t.Fatalf("DeleteRepositoryVersion(wrong password) = %+v", got)
	}
	if got := app.DeleteRepositoryVersion(dir, string(older), "password"); got.Code != 0 || got.ID != older || got.Warning != "" {
		t.Fatalf("DeleteRepositoryVersion = %+v, want deleted %s", got, older)
	}
	opened = app.OpenLocalRepository(dir)
	if opened.Code != 0 || len(opened.Versions) != 1 || opened.Versions[0].ID != newer {
		t.Fatalf("OpenLocalRepository = %+v, want only %s", opened, newer)
	}
	dst := t.TempDir()
	job := app.StartRepositoryRestore(dir, string(newer), manager.RepositoryRestoreOptions{Dst: dst, Password: "password"})
	if job.Code != 0 {
		t.Fatalf("StartRepositoryRestore = %+v", job)
	}
	if got := waitJob(t, job.JobID); got.State != manager.StateDone {
		t.Fatalf("restore = %+v", got)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "sample")); err != nil || string(got) != "new" {
		t.Fatalf("ReadFile(restored sample) = %q, %v, want new", got, err)
	}
}

func createRepositoryTaskWithVersions(t *testing.T) tasks.Task {
	t.Helper()
	src, dir := t.TempDir(), t.TempDir()
	task := tasks.Task{Name: "repository", Source: src, Destination: dir, TargetKind: tasks.TargetLocal}
	if err := manager.AddTask(task); err != nil {
		t.Fatal(err)
	}
	local, err := repository.OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []string{"old", "new"} {
		if err := os.WriteFile(filepath.Join(src, "sample"), []byte(sample), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.BackupRepository(context.Background(), local, src, backup.PackOptions{Password: "password"}); err != nil {
			t.Fatal(err)
		}
	}
	return task
}
