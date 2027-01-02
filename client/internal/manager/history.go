package manager

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"client/internal/errs"
)

const historyLimit = 200

var historyMu sync.Mutex

// RunRecord 是一次已结束运行的结果；TaskID 用来跨任务改名关联记录
type RunRecord struct {
	ID       string     `json:"id"`
	Time     int64      `json:"time"` // 毫秒时间戳
	Kind     string     `json:"kind"`
	TaskID   string     `json:"task_id,omitempty"`
	Trigger  string     `json:"trigger,omitempty"`
	Task     string     `json:"task,omitempty"`
	Archive  string     `json:"archive,omitempty"`
	State    string     `json:"state"`
	Files    int        `json:"files"`
	Bytes    int64      `json:"bytes"`
	Renamed  int        `json:"renamed"`
	Skipped  int        `json:"skipped"`
	Duration int64      `json:"duration"`
	Skips    []SkipInfo `json:"skips"`
	Error    string     `json:"error,omitempty"`
	Code     int        `json:"code"`
}

// HistoryPath 返回运行记录文件的全路径
func HistoryPath() (string, error) {
	return Workspace{}.HistoryPath()
}

// HistoryPath 返回当前空间的运行记录路径
func (w Workspace) HistoryPath() (string, error) {
	return w.path("history.json")
}

// ListHistory 返回最近 200 条运行记录，最新的在最前面
func ListHistory() ([]RunRecord, error) {
	return Workspace{}.ListHistory()
}

// ListHistory 仅访问所选空间的运行记录
func (w Workspace) ListHistory() ([]RunRecord, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	path, err := w.HistoryPath()
	if err != nil {
		return nil, err
	}
	return loadHistory(path)
}

// recordJob 在作业结束后把快照写成一条记录，口令不在这里的字段里
func recordJob(j *job, started time.Time) error {
	finished := time.Now()
	record := RunRecord{
		ID:       j.id + "-" + strconv.FormatInt(finished.UnixNano(), 10),
		Time:     finished.UnixMilli(),
		Kind:     j.kind,
		TaskID:   j.taskID,
		Trigger:  j.trigger,
		Task:     j.task,
		Archive:  j.archive,
		State:    j.state,
		Duration: finished.Sub(started).Nanoseconds(),
		Skips:    []SkipInfo{},
	}
	if j.result != nil {
		record.Files = j.result.Files
		record.Bytes = j.result.Bytes
		record.Renamed = j.result.Renamed
		record.Skipped = j.result.Skipped
		record.Duration = j.result.Duration.Nanoseconds()
		record.Skips = append(record.Skips, j.result.Skips...)
		record.Error = j.result.Message
		record.Code = j.result.Code
	}
	// 作业运行期间可能发生账号切换，结果始终写给启动作业的人
	return j.workspace.appendHistory(record)
}

// appendHistory 把新记录放到最前面，并丢掉超过上限的旧记录
func (w Workspace) appendHistory(record RunRecord) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	path, err := w.HistoryPath()
	if err != nil {
		return err
	}
	list, err := loadHistory(path)
	if err != nil {
		return err
	}
	list = append([]RunRecord{record}, list...)
	if len(list) > historyLimit {
		list = list[:historyLimit]
	}
	return saveHistory(path, list)
}

// loadHistory 读记录文件；文件不存在时是空列表，字段不认识按坏配置报错
func loadHistory(path string) ([]RunRecord, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []RunRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var list []RunRecord
	if err := dec.Decode(&list); err != nil {
		return nil, errs.Wrapf(err, errs.InvalidArgument, "history file is invalid").At(path)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errs.New(errs.InvalidArgument).At(path)
	}
	if list == nil {
		list = []RunRecord{}
	}
	return list, nil
}

// saveHistory 先写临时文件再改名，失败不留半截记录
func saveHistory(path string, list []RunRecord) error {
	if list == nil {
		list = []RunRecord{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
