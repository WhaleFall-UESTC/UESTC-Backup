package manager

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"client/internal/errs"
)

func mustStart(t *testing.T, id string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatalf("Start job error = %v", err)
	}
	return id
}

func mustStartDone(t *testing.T, id string, err error) {
	t.Helper()
	id = mustStart(t, id, err)
	if s := waitState(t, id); s.State != StateDone {
		t.Fatalf("job %s State = %q, want done", id, s.State)
	}
}

func mustListHistory(t *testing.T) []RunRecord {
	t.Helper()
	runs, err := ListHistory()
	if err != nil {
		t.Fatalf("ListHistory() error = %v", err)
	}
	return runs
}

func historyFileBytes(t *testing.T) []byte {
	t.Helper()
	path, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	return data
}

// 跳过清单和部分备份类别码一起落盘
func TestHistoryRecordsSkips(t *testing.T) {
	useTempConfig(t)
	j := &job{
		id:      "job-skip",
		kind:    KindBackup,
		taskID:  "task-id",
		task:    "t",
		archive: "t.dbkp",
		state:   StateDone,
		result: &Result{
			Files:   1,
			Skipped: 1,
			Code:    int(errs.PartialBackup),
			Skips:   []SkipInfo{{Path: "locked.txt", Reason: "used by another process"}},
		},
	}
	if err := recordJob(j, time.Now()); err != nil {
		t.Fatalf("recordJob() error = %v", err)
	}
	runs := mustListHistory(t)
	if len(runs) != 1 {
		t.Fatalf("ListHistory() returned %d runs, want 1", len(runs))
	}
	if runs[0].Code != int(errs.PartialBackup) || runs[0].Skipped != 1 || len(runs[0].Skips) != 1 || runs[0].Skips[0].Path != "locked.txt" {
		t.Errorf("history run = %+v, want the skip list and partial-backup code", runs[0])
	}
}

// 没有记录文件时返回空列表，文件损坏时返回 InvalidArgument
func TestHistoryMissingAndInvalidFile(t *testing.T) {
	useTempConfig(t)
	runs, err := ListHistory()
	if err != nil {
		t.Fatalf("ListHistory() error = %v", err)
	}
	if runs == nil || len(runs) != 0 {
		t.Errorf("ListHistory() = %+v, want a non-nil empty list", runs)
	}

	path, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath() error = %v", err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListHistory(); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Errorf("ListHistory() on invalid file: error = %v, want errs.ErrInvalidArgument", err)
	}
}

// 超过 200 条时丢掉最旧的一条，新记录仍写在最前面
func TestHistoryKeepsOnlyLatest200(t *testing.T) {
	useTempConfig(t)
	path, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath() error = %v", err)
	}
	seed := make([]RunRecord, historyLimit)
	for i := range seed {
		seed[i] = RunRecord{ID: fmt.Sprintf("old-%03d", i), Time: int64(historyLimit-i) * 1000, Kind: KindVerify, State: StateDone}
	}
	if err := saveHistory(path, seed); err != nil {
		t.Fatalf("saveHistory() error = %v", err)
	}
	if err := (Workspace{}).appendHistory(RunRecord{ID: "new", Time: 300000, Kind: KindBackup, Task: "new", State: StateDone}); err != nil {
		t.Fatalf("appendHistory() error = %v", err)
	}

	runs := mustListHistory(t)
	if len(runs) != historyLimit {
		t.Fatalf("ListHistory() returned %d runs, want %d", len(runs), historyLimit)
	}
	if runs[0].ID != "new" {
		t.Errorf("newest run = %+v, want the new record", runs[0])
	}
	for _, run := range runs {
		if run.ID == "old-199" {
			t.Error("the oldest run was not dropped")
		}
	}
}
