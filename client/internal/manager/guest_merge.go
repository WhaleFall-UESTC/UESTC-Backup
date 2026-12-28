package manager

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"client/internal/errs"
	"client/internal/tasks"
)

// GuestTaskCount 返回可合并的本机游客任务数量
func GuestTaskCount() (int, error) {
	list, err := (Workspace{}).ListTasks()
	return len(slices.DeleteFunc(list, isRemoteTask)), err
}

func isRemoteTask(t tasks.Task) bool { return t.TargetKind == tasks.TargetRemote }

// MergeGuestTasks 将本机游客任务移入发起请求的账号
func (s *RemoteSession) MergeGuestTasks(target string) (int, error) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if target == "" || s.workspace.target != target {
		return 0, errs.New(errs.RemoteLoginRequired)
	}
	guest := Workspace{}
	for _, j := range jobs {
		if j.workspace == guest && j.state == StateRunning {
			return 0, errs.Newf(errs.JobBusy, "请等待游客作业结束后再合并")
		}
	}
	return s.workspace.mergeGuestTasks()
}

func (w Workspace) mergeGuestTasks() (int, error) {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	historyMu.Lock()
	defer historyMu.Unlock()

	guestPath, err := (Workspace{}).TasksPath()
	if err != nil {
		return 0, err
	}
	guest, err := tasks.Load(guestPath)
	if err != nil {
		return 0, err
	}
	remaining := slices.DeleteFunc(slices.Clone(guest), func(t tasks.Task) bool { return !isRemoteTask(t) })
	count := len(guest) - len(remaining)
	if count == 0 {
		return 0, nil
	}
	accountPath, err := w.TasksPath()
	if err != nil {
		return 0, err
	}
	account, err := tasks.Load(accountPath)
	if err != nil {
		return 0, err
	}
	merged, moved := combineGuestTasks(account, guest)
	historyPath, err := w.HistoryPath()
	if err != nil {
		return 0, err
	}
	oldHistory, newHistory, err := combineGuestHistory(historyPath, moved)
	if err != nil {
		return 0, err
	}
	if err := saveHistory(historyPath, newHistory); err != nil {
		return 0, err
	}
	if err := saveTasks(accountPath, merged); err != nil {
		return 0, errors.Join(err, saveHistory(historyPath, oldHistory))
	}
	if err := saveTasks(guestPath, remaining); err != nil {
		return 0, errors.Join(err, saveTasks(accountPath, account), saveHistory(historyPath, oldHistory))
	}
	return count, nil
}

func combineGuestTasks(account, guest []tasks.Task) ([]tasks.Task, []tasks.Task) {
	merged := slices.Clone(account)
	accountIDs := make(map[string]bool, len(account))
	for _, task := range account {
		accountIDs[task.ID] = true
	}
	var moved []tasks.Task
	for _, task := range guest {
		if isRemoteTask(task) {
			continue
		}
		moved = append(moved, task)
		// 上一次写入账号任务后若进程退出，重新合并时按任务 ID 去重
		if accountIDs[task.ID] {
			continue
		}
		name := task.Name
		for suffix := 2; tasks.Find(merged, task.Name) >= 0; suffix++ {
			task.Name = fmt.Sprintf("%s (%d)", name, suffix)
		}
		merged = append(merged, task)
		accountIDs[task.ID] = true
	}
	return merged, moved
}

func combineGuestHistory(path string, moved []tasks.Task) ([]RunRecord, []RunRecord, error) {
	pathGuest, err := (Workspace{}).HistoryPath()
	if err != nil {
		return nil, nil, err
	}
	guest, err := loadHistory(pathGuest)
	if err != nil {
		return nil, nil, err
	}
	account, err := loadHistory(path)
	if err != nil {
		return nil, nil, err
	}
	movedIDs := make(map[string]bool)
	movedPaths := make(map[string]bool)
	for _, task := range moved {
		movedIDs[task.ID] = true
		movedPaths[task.Destination] = true
	}
	seen := make(map[string]bool)
	for _, record := range account {
		seen[record.ID] = true
	}
	merged := slices.Clone(account)
	for _, record := range guest {
		matches := movedIDs[record.TaskID] || (record.Kind != KindBackup && movedPaths[record.Archive])
		if matches && !seen[record.ID] {
			merged = append(merged, record)
			seen[record.ID] = true
		}
	}
	slices.SortStableFunc(merged, func(a, b RunRecord) int { return cmp.Compare(b.Time, a.Time) })
	return account, merged[:min(len(merged), historyLimit)], nil
}
