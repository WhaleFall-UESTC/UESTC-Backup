package manager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestLocalTaskSaveAndDelete(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "local")
	task.TargetKind = tasks.TargetLocal
	task.Destination = filepath.Join(t.TempDir(), "missing", "repository")
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	if err := SaveTask(task.Name, task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil || len(list) != 1 || list[0].Destination != task.Destination || list[0].TargetKind != tasks.TargetLocal {
		t.Fatalf("ListTasks() = %v, %v, want local task", list, err)
	}
	if _, err := StartBackup(task.Name, ""); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("StartBackup() = %v, want missing password", err)
	}
	if err := DeleteTask(task.Name, true); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("DeleteTask(true) = %v, want invalid argument", err)
	}
	if list, err := ListTasks(); err != nil || len(list) != 1 {
		t.Fatalf("ListTasks() = %v, %v, want retained task", list, err)
	}
	if err := DeleteTask(task.Name, false); err != nil {
		t.Fatal(err)
	}
	local, err := repository.OpenLocal(task.Destination)
	if err != nil {
		t.Fatal(err)
	}
	if local.Path() != task.Destination {
		t.Fatalf("Path() = %q, want %q", local.Path(), task.Destination)
	}
}

func TestLocalTaskRejectsInvalidDestination(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "local")
	task.TargetKind = tasks.TargetLocal

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(task.Source, "missing", "repository")
	for _, destination := range []string{inside, file, filepath.Join(file, "repository")} {
		task.Destination = destination
		if err := AddTask(task); !errors.Is(err, errs.ErrInvalidArgument) {
			t.Fatalf("AddTask(%q) = %v, want invalid argument", destination, err)
		}
	}
	if _, err := os.Stat(filepath.Dir(inside)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat(%q) = %v, want not exist", filepath.Dir(inside), err)
	}
}

func TestLocalTaskSaveCanRetry(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "local")
	task.TargetKind, task.Destination = tasks.TargetLocal, t.TempDir()
	cfg, err := TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	if err := AddTask(task); err == nil {
		t.Fatal("AddTask accepted an unwritable configuration")
	}
	if _, err := repository.OpenLocal(task.Destination); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfg + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}

	other := t.TempDir()
	task.Destination = other
	if err := AddTask(task); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("AddTask(duplicate) = %v, want invalid argument", err)
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Fatalf("ReadDir() = %v, %v, want uninitialized directory", entries, err)
	}
}

func TestJobSeparatesExclusionsFromReadFailures(t *testing.T) {
	useTempConfig(t)
	src := t.TempDir()
	for _, name := range []string{"样本.bin", "笔记.txt", "草稿.tmp"} {
		if err := os.WriteFile(filepath.Join(src, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, failNote := range []bool{true, false} {
		id, err := start(jobSpec{kind: KindBackup}, func(context.Context, func(backup.Progress)) (*Result, error) {
			return sampleJobResult(src, func(path string) ([]byte, error) {
				if failNote && filepath.Base(path) == "笔记.txt" {
					return nil, os.ErrPermission
				}
				return os.ReadFile(path)
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		snap := waitState(t, id)
		if snap.State != StateDone || snap.Result == nil {
			t.Fatalf("GetJob() = %+v, want done with result", snap)
		}
		checkExclusionResult(t, snap.Result, "笔记.txt", failNote)
	}
}

func checkExclusionResult(t *testing.T, result *Result, missing string, failNote bool) {
	t.Helper()
	if !reflect.DeepEqual(result.Excluded, []string{"草稿.tmp"}) {
		t.Fatalf("Excluded = %v, want 草稿.tmp", result.Excluded)
	}
	if failNote {
		if result.Code != int(errs.PartialBackup) || result.Skipped != 1 || len(result.Skips) != 1 || result.Skips[0].Path != missing {
			t.Fatalf("Result = %+v, want partial with one read failure", result)
		}
	} else if result.Code != 0 || result.Skipped != 0 || len(result.Skips) != 0 {
		t.Fatalf("Result = %+v, want success with no read failures", result)
	}
}

func sampleJobResult(src string, readFile func(string) ([]byte, error)) (*Result, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	result := &Result{}
	for _, entry := range entries {
		name := entry.Name()
		if excluded, _ := filepath.Match("*.tmp", name); excluded {
			result.Excluded = append(result.Excluded, name)
			continue
		}
		if _, err := readFile(filepath.Join(src, name)); err != nil {
			result.Skips = append(result.Skips, SkipInfo{Path: name, Reason: err.Error()})
			continue
		}
		result.Files++
	}
	result.Skipped = len(result.Skips)
	return result, nil
}

func TestLocalRepositoryBackupJob(t *testing.T) {
	useTempConfig(t)
	task := tasks.Task{Name: "local", Source: flatSource(t, 1), Destination: t.TempDir(), Algorithm: "none", TargetKind: tasks.TargetLocal}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	if _, err := StartBackup(task.Name, ""); err == nil {
		t.Fatal("StartBackup(empty password) succeeded")
	}
	id, err := StartBackup(task.Name, "password")
	if err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, id); s.State != StateDone || s.Result.Files != 1 {
		t.Fatalf("backup = %+v", s)
	}
	local, err := repository.OpenLocal(task.Destination)
	if err != nil {
		t.Fatal(err)
	}
	list, err := local.ListVersions(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("ListVersions = %v, %v", list, err)
	}
	useTempConfig(t)
	id, err = StartRepositoryRestore(task.Destination, list[0].ID, RepositoryRestoreOptions{Dst: t.TempDir(), Password: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, id); s.State != StateDone || s.Result.Files != 1 {
		t.Fatalf("restore = %+v", s)
	}
}

func TestLocalRepositoryBackupJobFailure(t *testing.T) {
	useTempConfig(t)
	task := tasks.Task{Name: "local", Source: flatSource(t, 1), Destination: t.TempDir(), Algorithm: "none", TargetKind: tasks.TargetLocal}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(task.Source, task.Source+"-moved"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Rename(task.Source+"-moved", task.Source) }()
	id, err := StartBackup(task.Name, "password")
	if err != nil {
		t.Fatal(err)
	}
	s := waitState(t, id)
	if s.State != StateFailed || s.Result.Code != int(errs.PartialBackup) || s.Result.Skipped != 1 || len(s.Result.Skips) != 1 {
		t.Fatalf("backup = %+v, result %+v", s, s.Result)
	}
}
func TestBackupPartialResult(t *testing.T) {
	for _, local := range []bool{false, true} {
		name := "archive"
		if local {
			name = "local"
		}
		t.Run(name, func(t *testing.T) {
			useTempConfig(t)
			src := flatSource(t, 2)
			if err := os.WriteFile(filepath.Join(src, "草稿.tmp"), []byte("draft"), 0o600); err != nil {
				t.Fatal(err)
			}
			filter := backup.Filter{ExcludeFiles: []string{"*.tmp"}}
			task := tasks.Task{Name: name, Source: src, Destination: filepath.Join(t.TempDir(), "backup.dbkp"), Algorithm: "none", Filter: &filter}
			password := ""
			if local {
				password = "password"
				task.TargetKind, task.Destination = tasks.TargetLocal, t.TempDir()
			}
			if err := AddTask(task); err != nil {
				t.Fatal(err)
			}
			const skipped = "f0001.txt"
			removed := false
			stop := Subscribe(func(s Snapshot) {
				if s.State == StateRunning && s.TotalFiles == 2 && !removed {
					removed = true
					if err := os.Remove(filepath.Join(src, skipped)); err != nil {
						t.Error(err)
					}
				}
			})
			defer stop()
			id, err := StartBackup(name, password)
			if err != nil {
				t.Fatal(err)
			}
			s := waitState(t, id)
			r := s.Result
			if s.State != StateDone || r == nil || r.Files != 1 || r.Bytes != 4 {
				t.Fatalf("backup = %+v, result = %+v, want partial success with one 4-byte file", s, r)
			}
			checkExclusionResult(t, r, skipped, true)
			if r.Skips[0].Reason == "" {
				t.Fatalf("skip = %+v, want a read failure reason", r.Skips[0])
			}
			runs := mustListHistory(t)
			if len(runs) != 1 || runs[0].State != s.State || runs[0].Code != r.Code ||
				runs[0].Files != r.Files || runs[0].Bytes != r.Bytes ||
				runs[0].Skipped != r.Skipped || !reflect.DeepEqual(runs[0].Skips, r.Skips) {
				t.Fatalf("history = %+v, want backup result %+v", runs, r)
			}
		})
	}
}
