//go:build darwin || windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/tasks"
)

func archiveEditor(t *testing.T) (*App, tasks.Task) {
	t.Helper()
	config := t.TempDir()
	t.Setenv("APPDATA", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	t.Chdir(t.TempDir())
	return NewApp(), tasks.Task{
		Name: "单文件", Source: t.TempDir(), TargetKind: tasks.TargetArchive,
		Algorithm: "none", Destination: filepath.Join(t.TempDir(), "笔记 1.dbkp"),
	}
}

func TestArchivePathRejectsRelativeTarget(t *testing.T) {
	app, task := archiveEditor(t)
	bad := task
	bad.Destination = strings.ReplaceAll(task.Destination, "/", `\`)
	if filepath.IsAbs(bad.Destination) {
		bad.Destination = `C:笔记.dbkp`
	}
	if r := app.AddTask(bad); r.Code != int(errs.InvalidArgument) {
		t.Fatalf("AddTask(%q) = %+v, want invalid argument", bad.Destination, r)
	}
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r)
	}
	if r := app.SaveTask(task.Name, bad); r.Code != int(errs.InvalidArgument) {
		t.Errorf("SaveTask(%q) = %+v, want invalid argument", bad.Destination, r)
	}
	if got := app.ListTasks().Tasks[0].Destination; got != task.Destination {
		t.Errorf("saved destination = %q, want %q", got, task.Destination)
	}
}

func saveLegacyTask(t *testing.T, app *App, task tasks.Task) string {
	t.Helper()
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r)
	}
	list := app.ListTasks().Tasks
	bad, err := filepath.Abs(strings.ReplaceAll(task.Destination, "/", `\`))
	if err != nil {
		t.Fatal(err)
	}
	list[0].Destination = bad
	path, err := manager.TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.Save(path, list); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("旧归档"), 0600); err != nil {
		t.Fatal(err)
	}
	return bad
}

func TestArchivePathOldTaskKeepsArchive(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("旧版在 Unix 上把整条路径写成了文件名")
	}
	app, task := archiveEditor(t)
	bad := saveLegacyTask(t, app, task)
	parts := app.SplitArchivePath(bad)
	if parts.Code != int(errs.InvalidArgument) || parts.Dir != "" || parts.File != filepath.Base(task.Destination) {
		t.Fatalf("SplitArchivePath(%q) = %+v, want only the filename", bad, parts)
	}
	r := app.StartBackup(task.Name, "")
	if r.JobID != "" {
		waitJob(t, r.JobID)
	}
	if r.Code != int(errs.InvalidArgument) || r.Message == "" {
		t.Errorf("StartBackup() = %+v, want a request to reselect the destination", r)
	}
	if r := app.SaveTask(task.Name, task); r.Code != 0 {
		t.Fatal(r)
	}
	if got, err := os.ReadFile(bad); err != nil || string(got) != "旧归档" {
		t.Errorf("ReadFile(old) = %q, %v, want unchanged archive", got, err)
	}
}

func TestArchivePathRoundTrip(t *testing.T) {
	app, task := archiveEditor(t)
	dir := filepath.Join(t.TempDir(), "我的 备份")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task.Source, "笔记"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "文档 1.dbkp")
	preview := app.ArchivePath(task.Source, dir+string(filepath.Separator), "文档 1.dbkp")
	if preview.Code != 0 || preview.Path != want {
		t.Fatalf("ArchivePath() = %+v, want %q", preview, want)
	}
	task.Destination = preview.Path
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r)
	}
	stored := app.ListTasks().Tasks[0]
	parts := app.SplitArchivePath(stored.Destination)
	if parts.Code != 0 || parts.Dir != dir || parts.File != "文档 1.dbkp" {
		t.Fatalf("SplitArchivePath() = %+v, want original directory and name", parts)
	}
	stored.Destination = app.ArchivePath(stored.Source, parts.Dir, parts.File).Path
	if r := app.SaveTask(stored.Name, stored); r.Code != 0 {
		t.Fatal(r)
	}
	if got := app.ListTasks().Tasks[0].Destination; got != want {
		t.Fatalf("saved destination = %q, want %q", got, want)
	}
	check := func(job JobReply) {
		t.Helper()
		if job.Code != 0 {
			t.Fatal(job)
		}
		if s := waitJob(t, job.JobID); s.State != manager.StateDone {
			t.Fatalf("job %s = %s, %+v, want done", job.JobID, s.State, s.Result)
		}
	}
	check(app.StartBackup(task.Name, ""))
	check(app.StartVerify(want, ""))
	dst := t.TempDir()
	check(app.StartRestore(want, dst, "", 0, nil))
	if b, err := os.ReadFile(filepath.Join(dst, "笔记")); err != nil || string(b) != "data" {
		t.Errorf("ReadFile() = %q, %v, want data", b, err)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Errorf("working directory = %v, %v, want empty", files, err)
	}
}

func TestArchivePathRoots(t *testing.T) {
	app := NewApp()
	roots := []string{"/"}
	if filepath.Separator == '\\' {
		roots = []string{`D:\`, `\\server\share\`}
	}
	src := filepath.Join(t.TempDir(), "源 目录") + string(filepath.Separator)
	for _, root := range roots {
		want := root + "源 目录.dbkp"
		r := app.ArchivePath(src, root, "")
		if r.Code != 0 || r.Path != want {
			t.Errorf("ArchivePath(%q) = %+v, want %q", root, r, want)
		}
		p := app.SplitArchivePath(want)
		if got := app.ArchivePath(src, p.Dir, p.File); got.Code != 0 || got.Path != want {
			t.Errorf("reopened %q = %+v, want original path", want, got)
		}
	}
}

func TestArchivePathWindowsDriveSource(t *testing.T) {
	if filepath.Separator != '\\' {
		t.Skip("仅 Windows 支持跨盘符备份")
	}
	app := NewApp()
	for _, src := range []string{`C:\`, `\\server\share\`} {
		r := app.ArchivePath(src, `D:\`, "")
		if r.Code != 0 || r.Path != `D:\backup.dbkp` {
			t.Errorf("ArchivePath(%q) = %+v, want D:/backup.dbkp", src, r)
		}
	}
}

func TestArchivePathInvalidInput(t *testing.T) {
	app, task := archiveEditor(t)
	dir := filepath.Dir(task.Destination)
	for _, f := range []string{".", "..", "../x.dbkp", "sub/x.dbkp", `..\x.dbkp`, task.Destination} {
		if r := app.ArchivePath(task.Source, dir, f); r.Code == 0 || r.Path != "" {
			t.Errorf("ArchivePath(file %q) = %+v, want rejection", f, r)
		}
	}
	for _, d := range []string{"", "relative", task.Source, filepath.Join(task.Source, "sub")} {
		if r := app.ArchivePath(task.Source, d, "x.dbkp"); r.Code == 0 || r.Path != "" {
			t.Errorf("ArchivePath(dir %q) = %+v, want rejection", d, r)
		}
	}
}
