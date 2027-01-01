package manager

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func missingLocalTask(t *testing.T) (*Scheduler, tasks.Task) {
	t.Helper()
	useTempConfig(t)
	task := tasks.Task{
		Name: "local", Source: flatSource(t, 1), Destination: filepath.Join(t.TempDir(), "repository"),
		Algorithm: "none", TargetKind: tasks.TargetLocal,
	}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	return NewScheduler(&RemoteSession{}), task
}

func TestRecreateLocalRepository(t *testing.T) {
	scheduler, task := missingLocalTask(t)
	const password = "fixture password"
	runFilteredBackup(t, task.Name, password)
	old := task.Destination + "-old"
	if err := os.Rename(task.Destination, old); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	missing := errs.New(errs.LocalRepositoryMissing)
	if _, err := scheduler.StartBackup(task.Name, password); !errors.Is(err, missing) {
		t.Fatalf("StartBackup(%q) = %v, want eligible missing repository", task.Name, err)
	}
	assertMissingLocalTarget(t, task.Destination)
	if err := os.Rename(old, task.Destination); err != nil {
		t.Fatal(err)
	}

	if id, err := scheduler.RecreateLocalRepository(task.ID, task.Destination, password, false); id != "" || err == nil || errors.Is(err, missing) {
		t.Fatalf("RecreateLocalRepository(restored original) = %q, %v, want rejection", id, err)
	}
	originalVersion := onlyLocalVersion(t, task.Destination)
	if err := os.Rename(task.Destination, old); err != nil {
		t.Fatal(err)
	}
	id, err := scheduler.RecreateLocalRepository(task.ID, task.Destination, password, false)
	if err != nil {
		t.Fatal(err)
	}
	if job := waitState(t, id); job.State != StateDone || job.Result.Files != 1 {
		t.Fatalf("RecreateLocalRepository(%q) = %+v, want successful backup", task.Name, job)
	}

	version := onlyLocalVersion(t, task.Destination)
	if version == originalVersion {
		t.Fatalf("ListVersions(new repository) = %v, want a new first version", version)
	}
	assertRecreatedVersionRestores(t, task.Destination, version, password)
}

func onlyLocalVersion(t *testing.T, path string) repository.VersionID {
	t.Helper()
	store, err := repository.OpenLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	versions := filteredVersions(t, store)
	if len(versions) != 1 {
		t.Fatalf("ListVersions(%q) = %v, want one version", path, versions)
	}
	return versions[0].ID
}

func assertRecreatedVersionRestores(t *testing.T, path string, version repository.VersionID, password string) {
	t.Helper()
	dst := t.TempDir()
	id, err := StartRepositoryRestore(path, version, RepositoryRestoreOptions{Dst: dst, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	if job := waitState(t, id); job.State != StateDone || job.Result.Files != 1 {
		t.Fatalf("Recreated repository restore = %+v, want one restored file", job)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "f0000.txt")); err != nil || string(data) != "data" {
		t.Fatalf("ReadFile(restored file) = %q, %v, want %q", data, err, "data")
	}
}

func assertMissingLocalTarget(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat(%q) = %v, want absent target", path, err)
	}
}

func TestMissingRepositoryDoesNotRecreateAutomatically(t *testing.T) {
	scheduler, task := missingLocalTask(t)
	if err := os.Rename(task.Destination, task.Destination+"-old"); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	for _, trigger := range []string{"scheduled", "realtime"} {
		id, err := scheduler.remote.startTaskBackup(task, "fixture password", backupRun{trigger: trigger})
		if err != nil {
			t.Fatal(err)
		}
		status := waitState(t, id)
		if status.State != StateFailed || !strings.Contains(status.Result.Message, "找不到本地备份仓库") {
			t.Fatalf("Backup(%q) = %+v, want missing repository failure", trigger, status)
		}
		assertMissingLocalTarget(t, task.Destination)
	}
}

func TestMissingRepositoryRequiresAvailableSourceAndTarget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setup   func(*testing.T, tasks.Task) error
		message string
	}{
		{"source", func(_ *testing.T, task tasks.Task) error { return os.Rename(task.Source, task.Source+"-old") }, "找不到备份源目录"},
		{"parent", func(t *testing.T, task tasks.Task) error {
			return os.Rename(filepath.Dir(task.Destination), filepath.Join(t.TempDir(), "offline"))
		}, "请检查磁盘连接和文件夹位置"},
		{"occupied", func(_ *testing.T, task tasks.Task) error { return os.WriteFile(task.Destination, []byte("keep"), 0600) }, "已被占用"},
		{"damaged", func(_ *testing.T, task tasks.Task) error { return os.Mkdir(task.Destination, 0700) }, "仓库已损坏"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheduler, task := missingLocalTask(t)
			if err := os.RemoveAll(task.Destination); err != nil {
				t.Fatal(err)
			}
			if err := tc.setup(t, task); err != nil {
				t.Fatal(err)
			}
			_, err := scheduler.StartBackup(task.Name, "fixture password")
			if err == nil || errors.Is(err, errs.New(errs.LocalRepositoryMissing)) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("StartBackup(%q) = %v, want %q", tc.name, err, tc.message)
			}
			list, err := ListTasks()
			if err != nil {
				t.Fatal(err)
			}
			job, err := scheduler.RecreateLocalRepository(list[0].ID, task.Destination, "fixture password", false)
			if job != "" || err == nil || errors.Is(err, errs.New(errs.LocalRepositoryMissing)) {
				t.Fatalf("RecreateLocalRepository(%q) = %q, %v, want rejection", tc.name, job, err)
			}
		})
	}
}
