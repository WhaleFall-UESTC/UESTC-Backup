package manager

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"client/internal/backup"
	"client/internal/tasks"
)

func TestFilteredTaskPreviewAndArchive(t *testing.T) {
	useTempConfig(t)
	root := t.TempDir()
	for name, data := range map[string]string{"笔记.txt": "abc", "草稿.tmp": "draft"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	filter := backup.Filter{ExcludeFiles: []string{"*.tmp"}}
	task := tasks.Task{Name: "筛选", Source: root, Destination: filepath.Join(t.TempDir(), "test.dbkp"), Algorithm: "none", Filter: &filter}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Filter, &filter) {
		t.Fatalf("ListTasks() = %v, %v, want saved rules", list, err)
	}
	p, err := PreviewBackup(list[0].Source, filter)
	if err != nil || p.Files != 1 || p.Bytes != 3 || !slices.Equal(p.Paths, []string{"笔记.txt"}) || len(p.Skips) != 0 {
		t.Fatalf("PreviewBackup() = %+v, %v, want one 3-byte file", p, err)
	}
	if _, err := os.Stat(task.Destination); !os.IsNotExist(err) {
		t.Fatalf("preview created archive: %v", err)
	}
	checkFilteredTaskArchive(t, task, p.Paths)
}

func checkFilteredTaskArchive(t *testing.T, task tasks.Task, paths []string) {
	t.Helper()
	id, err := StartBackup(task.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	s := waitState(t, id)
	if s.State != StateDone || s.Result.Skipped != 0 || !slices.Equal(s.Result.Excluded, []string{"草稿.tmp"}) {
		t.Fatalf("backup = %+v, want success with one exclusion", s)
	}
	records, err := backup.Browse(task.Destination, "")
	if err != nil || len(records) != 1 || records[0].Path != paths[0] {
		t.Fatalf("Browse() = %v, %v, want preview path", records, err)
	}
}
