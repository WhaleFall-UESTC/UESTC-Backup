package main

import (
	"os"
	"path/filepath"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
)

func TestRetentionPreview(t *testing.T) {
	app := &App{ctx: t.Context()}
	dir := t.TempDir()
	policy := repository.Retention{Mode: "count", Value: 2}
	fillPreviewRepository(t, app, dir, policy)
	before := app.OpenLocalRepository(dir)
	got := app.PreviewRetention(dir, policy)
	if len(before.Versions) != 3 || got.Code != 0 || len(got.Versions) != 2 ||
		got.Versions[0].ID != before.Versions[1].ID || got.Versions[1].ID != before.Versions[2].ID {
		t.Fatalf("PreviewRetention() = %+v, want the two oldest versions", got)
	}
	if r := app.OpenLocalRepository(dir); len(r.Versions) != 3 {
		t.Fatal("preview removed a version")
	}
	if r := app.PreviewRetention(dir, repository.Retention{Mode: "days"}); r.Code != int(errs.InvalidArgument) {
		t.Fatalf("PreviewRetention(days=0) = %+v", r)
	}
}

func fillPreviewRepository(t *testing.T, app *App, dir string, policy repository.Retention) {
	t.Helper()
	if r := app.PreviewRetention(dir, policy); r.Code != 0 || len(r.Versions) != 0 {
		t.Fatalf("PreviewRetention(empty) = %+v", r)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("preview initialized a repository")
	}
	local, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	for _, data := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(src, "sample"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.BackupRepository(t.Context(), local, src, backup.PackOptions{Password: "pw"}); err != nil {
			t.Fatal(err)
		}
	}
}
