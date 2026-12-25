package manager

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"client/internal/backup"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestFilteredTaskSwitchesToLocalRepository(t *testing.T) {
	useTempConfig(t)
	root := filteredSource(t)
	minBytes := int64(4)
	filter := backup.Filter{IncludeDirs: []string{"文档"}, ExcludeFiles: []string{"*.tmp"}, MinBytes: &minBytes}
	task := tasks.Task{Name: "筛选", Source: root, Destination: filepath.Join(t.TempDir(), "test.dbkp"), Algorithm: "none", Filter: &filter}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	first, err := PreviewBackup(root, filter)
	want := []string{"文档", "文档/样本.bin", "文档/笔记.txt"}
	if err != nil || first.Files != 2 || !slices.Equal(first.Paths, want) {
		t.Fatalf("PreviewBackup() = %+v, %v, want %v", first, err, want)
	}
	archive := runFilteredBackup(t, task.Name, "")
	checkFilteredArchive(t, task.Destination, want)
	task.TargetKind, task.Destination = tasks.TargetLocal, t.TempDir()
	if err := SaveTask(task.Name, task); err != nil {
		t.Fatal(err)
	}
	savedFilter := loadSavedFilter(t, &filter)
	local, err := repository.OpenLocal(task.Destination)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewBackup(root, savedFilter)
	if err != nil || !reflect.DeepEqual(preview, first) {
		t.Fatalf("repository preview = %+v, %v, want %+v", preview, err, first)
	}
	if versions := filteredVersions(t, local); len(versions) != 0 {
		t.Fatalf("preview created versions: %v", versions)
	}
	const password = "password"
	if s := runFilteredBackup(t, task.Name, password); s.Result.Files != 2 || !slices.Equal(s.Result.Excluded, archive.Result.Excluded) {
		t.Fatalf("repository result = %+v, want archive selection %+v", s.Result, archive.Result)
	}
	versions := filteredVersions(t, local)
	if len(versions) != 1 {
		t.Fatalf("versions = %v, want one version", versions)
	}
	checkFilteredRestore(t, task.Destination, versions[0].ID, password, want)
	checkPreviewAfterRemoval(t, local, root, savedFilter, want[:2])
}

func loadSavedFilter(t *testing.T, filter *backup.Filter) backup.Filter {
	t.Helper()
	list, err := ListTasks()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Filter, filter) {
		t.Fatalf("ListTasks() = %v, %v, want saved rules", list, err)
	}
	return *list[0].Filter
}

func checkPreviewAfterRemoval(t *testing.T, local *repository.Local, root string, filter backup.Filter, want []string) {
	t.Helper()
	versions := filteredVersions(t, local)
	if err := os.Remove(filepath.Join(root, "文档", "笔记.txt")); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewBackup(root, filter)
	if err != nil || preview.Files != 1 || !slices.Equal(preview.Paths, want) {
		t.Fatalf("second preview = %+v, %v, want %v", preview, err, want)
	}
	if got := filteredVersions(t, local); !reflect.DeepEqual(got, versions) {
		t.Fatalf("second preview changed versions: %v, want %v", got, versions)
	}
}

func filteredSource(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"文档/样本.bin", "文档/笔记.txt", "文档/草稿.tmp", "其他/忽略.txt"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runFilteredBackup(t *testing.T, name, password string) Snapshot {
	t.Helper()
	id, err := StartBackup(name, password)
	if err != nil {
		t.Fatal(err)
	}
	s := waitState(t, id)
	if s.State != StateDone || s.Result.Code != 0 || s.Result.Skipped != 0 {
		t.Fatalf("backup = %+v, result = %+v, want complete success", s, s.Result)
	}
	return s
}

func checkFilteredArchive(t *testing.T, archive string, want []string) {
	t.Helper()
	records, err := backup.Browse(archive, "")
	if err != nil || len(records) != len(want) {
		t.Fatalf("Browse() = %v, %v, want %v", records, err, want)
	}
	for i, record := range records {
		if record.Path != want[i] {
			t.Fatalf("archive path = %q, want %q", record.Path, want[i])
		}
	}
}

func filteredVersions(t *testing.T, local *repository.Local) []repository.VersionInfo {
	t.Helper()
	versions, err := local.ListVersions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func checkFilteredRestore(t *testing.T, path string, version repository.VersionID, password string, want []string) {
	t.Helper()
	dst := t.TempDir()
	id, err := StartRepositoryRestore(path, version, RepositoryRestoreOptions{Dst: dst, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, id); s.State != StateDone || s.Result.Code != 0 {
		t.Fatalf("restore = %+v, result = %+v", s, s.Result)
	}
	var paths []string
	err = fs.WalkDir(os.DirFS(dst), ".", func(path string, _ fs.DirEntry, err error) error {
		if err == nil && path != "." {
			paths = append(paths, path)
		}
		return err
	})
	if err != nil || !slices.Equal(paths, want) {
		t.Fatalf("restored paths = %v, %v, want %v", paths, err, want)
	}
}
