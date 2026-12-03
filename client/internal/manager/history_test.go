package manager

import (
	"strings"
	"testing"

	"client/internal/backup"
)

// 备份、校验、还原各留一条，按结束时间倒序，目标和结果都完整
func TestHistoryRecordsAllJobKinds(t *testing.T) {
	useTempConfig(t)
	task := addBackupTask(t, "t", flatSource(t, 2), "")
	stored, err := ListTasks()
	if err != nil {
		t.Fatalf("ListTasks() error = %v", err)
	}

	id, err := StartBackup(task.Name, "")
	mustStartDone(t, id, err)
	id, err = StartVerify(task.Destination, "")
	mustStartDone(t, id, err)
	id, err = StartRestore(task.Destination, t.TempDir(), "", backup.ConflictFail, nil)
	mustStartDone(t, id, err)

	runs := mustListHistory(t)
	if len(runs) != 3 {
		t.Fatalf("ListHistory() returned %d runs, want 3", len(runs))
	}
	if runs[0].Kind != KindRestore || runs[1].Kind != KindVerify || runs[2].Kind != KindBackup {
		t.Errorf("history order = %s, %s, %s, want restore, verify, backup", runs[0].Kind, runs[1].Kind, runs[2].Kind)
	}
	for i, run := range runs {
		if run.State != StateDone || run.Files != 2 || run.Time == 0 || run.Duration < 0 {
			t.Errorf("run %d = %+v, want done with 2 files and timing", i, run)
		}
	}
	if runs[0].Archive != task.Destination || runs[1].Archive != task.Destination {
		t.Errorf("verify/restore archives = %q, %q, want %q", runs[0].Archive, runs[1].Archive, task.Destination)
	}
	if runs[2].TaskID != stored[0].ID || runs[2].Task != task.Name {
		t.Errorf("backup identity = %q/%q, want %q/%q", runs[2].TaskID, runs[2].Task, stored[0].ID, task.Name)
	}
}

// 记录落盘后不依赖内存里的作业表，任务改名也不会断开旧记录
func TestHistoryPersistsAcrossManagerResetAndRename(t *testing.T) {
	useTempConfig(t)
	task := addBackupTask(t, "before", flatSource(t, 1), "")
	id, err := StartBackup(task.Name, "")
	mustStartDone(t, id, err)

	renamed := task
	renamed.Name = "after"
	if err := SaveTask(task.Name, renamed); err != nil {
		t.Fatalf("SaveTask() error = %v", err)
	}
	id, err = StartBackup(renamed.Name, "")
	mustStartDone(t, id, err)

	jobsMu.Lock()
	jobs = map[string]*job{}
	jobsMu.Unlock()
	runs := mustListHistory(t)
	if len(runs) != 2 {
		t.Fatalf("ListHistory() returned %d runs, want 2", len(runs))
	}
	if runs[0].Task != "after" || runs[1].Task != "before" || runs[0].TaskID == "" || runs[0].TaskID != runs[1].TaskID {
		t.Errorf("renamed history = %+v, want both runs under one task ID", runs)
	}
}

// 取消和失败也留记录，错误正文入库，但口令不出现在记录文件里
func TestHistoryRecordsCancelAndFailureWithoutPassword(t *testing.T) {
	useTempConfig(t)
	const password = "history-secret-password"
	task := addBackupTask(t, "encrypted", flatSource(t, 1), password)
	id, err := StartBackup(task.Name, password)
	mustStartDone(t, id, err)

	id, err = StartVerify(task.Destination, "wrong-password")
	id = mustStart(t, id, err)
	if s := waitState(t, id); s.State != StateFailed {
		t.Fatalf("verify State = %q, want failed", s.State)
	}

	cancelTask := addBackupTask(t, "cancel", flatSource(t, 3000), "")
	id, err = StartBackup(cancelTask.Name, "")
	id = mustStart(t, id, err)
	ch, unsub := collectEvents(4096)
	defer unsub()
	waitForEvent(t, ch, func(e event) bool { return e.snap.DoneFiles > 0 })
	if err := Cancel(id); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	if s := waitState(t, id); s.State != StateCancelled {
		t.Fatalf("cancelled State = %q, want cancelled", s.State)
	}

	runs := mustListHistory(t)
	if len(runs) != 3 {
		t.Fatalf("ListHistory() returned %d runs, want 3", len(runs))
	}
	if runs[0].State != StateCancelled || runs[1].State != StateFailed || runs[1].Error == "" {
		t.Errorf("latest runs = %+v, want cancelled then failed with an error", runs)
	}
	data := historyFileBytes(t)
	if strings.Contains(string(data), password) || strings.Contains(string(data), "wrong-password") {
		t.Error("history file contains a password")
	}
}
