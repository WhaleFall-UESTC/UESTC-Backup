package manager

import (
	"os"
	"path/filepath"
	"testing"

	"client/internal/tasks"
)

func TestMergeGuestTasks(t *testing.T) {
	useTempConfig(t)
	guest := Workspace{}
	account := Workspace{target: "https://example.test/repos/private"}
	session := RemoteSession{workspace: account}
	task := sampleTask(t, "daily")
	task.TargetKind = tasks.TargetLocal
	task.Destination = t.TempDir()
	task.Schedule = &tasks.Schedule{Interval: "day"}
	if err := guest.AddTask(task); err != nil {
		t.Fatal(err)
	}
	if err := account.AddTask(sampleTask(t, "daily")); err != nil {
		t.Fatal(err)
	}
	list, err := guest.ListTasks()
	if err != nil || len(list) != 1 {
		t.Fatalf("guest.ListTasks() = %v, %v, want one task", list, err)
	}
	saved := list[0]
	if err := guest.appendHistory(RunRecord{ID: "run", Kind: KindBackup, TaskID: saved.ID, Task: saved.Name, Time: 10}); err != nil {
		t.Fatal(err)
	}
	if err := guest.appendHistory(RunRecord{ID: "restore", Kind: KindRestore, Archive: saved.Destination}); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{1, 0} {
		if got, err := session.MergeGuestTasks(account.Target()); err != nil || got != count {
			t.Fatalf("MergeGuestTasks() = %v, %v, want %v, nil", got, err, count)
		}
	}
	list, err = account.ListTasks()
	if err != nil || len(list) != 2 || list[1].Name != "daily (2)" || list[1].ID != saved.ID ||
		list[1].Destination != saved.Destination || list[1].Schedule == nil || *list[1].Schedule != *saved.Schedule {
		t.Fatalf("account.ListTasks() = %v, %v, want original and renamed guest task", list, err)
	}
	if list, err := guest.ListTasks(); err != nil || len(list) != 0 {
		t.Fatalf("guest.ListTasks() = %v, %v, want empty", list, err)
	}
	if runs, err := account.ListHistory(); err != nil || len(runs) != 2 || runs[0].TaskID != saved.ID || runs[1].ID != "restore" {
		t.Fatalf("account.ListHistory() = %v, %v, want imported task history", runs, err)
	}
}

func TestMergeGuestTasksPreservesGuestOnFailure(t *testing.T) {
	useTempConfig(t)
	guest := Workspace{}
	account := Workspace{target: "https://example.test/repos/private"}
	session := RemoteSession{workspace: account}
	if err := guest.AddTask(sampleTask(t, "daily")); err != nil {
		t.Fatal(err)
	}
	if _, err := session.MergeGuestTasks("https://example.test/repos/other"); err == nil {
		t.Fatal("MergeGuestTasks(other) = nil, want account mismatch")
	}
	path, err := guest.TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Clean(path+".tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := session.MergeGuestTasks(account.Target()); err == nil {
		t.Fatal("MergeGuestTasks() = nil, want write error")
	}
	if list, err := guest.ListTasks(); err != nil || len(list) != 1 {
		t.Fatalf("guest.ListTasks() = %v, %v, want original task", list, err)
	}
	if list, err := account.ListTasks(); err != nil || len(list) != 0 {
		t.Fatalf("account.ListTasks() = %v, %v, want empty", list, err)
	}
}
