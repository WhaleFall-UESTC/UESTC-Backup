package manager

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"client/internal/backup"
	"client/internal/tasks"
)

func TestCombinedTaskPreviewAndArchive(t *testing.T) {
	useTempConfig(t)
	root := t.TempDir()
	mod := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	for name, data := range map[string]string{"入选.txt": "abc", "排除.txt": "abcd", "小.txt": "ab"} {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	filter := backup.Filter{
		IncludePaths: []string{"*.txt"}, ExcludePaths: []string{"排除.txt"},
		IncludeFiles: []string{"*.txt"}, MinBytes: new(int64(3)), MaxBytes: new(int64(4)),
		ModifiedFrom: mod.Format(time.RFC3339), ModifiedTo: mod.Format(time.RFC3339),
	}
	task := tasks.Task{Name: "组合筛选", Source: root, Destination: filepath.Join(t.TempDir(), "test.dbkp"), Algorithm: "none", Filter: &filter}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Filter, &filter) {
		t.Fatalf("saved filter = %v, %v", list, err)
	}
	p, err := PreviewBackup(list[0].Source, *list[0].Filter)
	if err != nil || p.Files != 1 || p.Bytes != 3 || !slices.Equal(p.Paths, []string{"入选.txt"}) {
		t.Fatalf("preview = %+v, %v", p, err)
	}
	checkCombinedArchive(t, task, p)
}

func checkCombinedArchive(t *testing.T, task tasks.Task, p FilterPreview) {
	t.Helper()
	if _, err := os.Stat(task.Destination); !os.IsNotExist(err) {
		t.Fatalf("preview created archive: %v", err)
	}
	id, err := StartBackup(task.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	s := waitState(t, id)
	if s.State != StateDone || s.Result.Skipped != 0 || s.Result.Files != p.Files || s.Result.Bytes != p.Bytes {
		t.Fatalf("backup result = %+v, preview = %+v", s, p)
	}
	records, err := backup.Browse(task.Destination, "")
	if err != nil || len(records) != 1 || records[0].Path != p.Paths[0] || records[0].Size != p.Bytes {
		t.Fatalf("Browse = %v, %v, preview = %+v", records, err, p)
	}
}

func TestCombinedTaskRejectsInvalidBounds(t *testing.T) {
	useTempConfig(t)
	task := tasks.Task{Name: "错误范围", Source: t.TempDir(), Destination: filepath.Join(t.TempDir(), "test.dbkp"), Algorithm: "none",
		Filter: &backup.Filter{MinBytes: new(int64(5)), MaxBytes: new(int64(4))}}
	if err := AddTask(task); err == nil {
		t.Fatal("invalid range saved")
	}
	list, err := ListTasks()
	if err != nil || len(list) != 0 {
		t.Fatalf("task list = %v, %v", list, err)
	}
}
