package tasks

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
)

// TargetKind 决定 Destination 是归档路径、仓库目录还是远端标识
type TargetKind string

// 旧任务缺少类型时使用 TargetArchive
const (
	TargetArchive TargetKind = "archive"
	TargetLocal   TargetKind = "local_repository"
	TargetRemote  TargetKind = "remote_repository"
)

// Task 是一条备份任务。口令不落盘，Encrypted 只记这个任务加密，跑的时候口令单独给
type Task struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Source      string     `json:"source"`
	Destination string     `json:"destination"`
	TargetKind  TargetKind `json:"target_kind"`
	Algorithm   string     `json:"algorithm"`
	Encrypted   bool       `json:"encrypted"`

	Retention repository.Retention `json:"retention,omitzero"`
	Filter    *backup.Filter       `json:"filter,omitempty"`
	Schedule  *Schedule            `json:"schedule,omitempty"`
}

// Load 读出任务列表；文件不存在时是空列表。字段名不认识或任务缺少 ID 按坏配置报错
func Load(path string) ([]Task, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var list []Task
	if err := dec.Decode(&list); err != nil {
		return nil, errs.Wrapf(err, errs.InvalidArgument, "task file is invalid").At(path)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errs.New(errs.InvalidArgument).At(path)
	}
	for i := range list {
		t := &list[i]
		kind, err := normalizeTarget(t.TargetKind)
		if err != nil {
			return nil, errs.Wrapf(err, errs.InvalidArgument, "task %q", t.Name).At(path)
		}
		t.TargetKind = kind
		if err := t.validateRetention(kind); err != nil {
			return nil, errs.Wrapf(err, errs.InvalidArgument, "task %q", t.Name).At(path)
		}
		if err := t.validateFilter(kind); err != nil {
			return nil, errs.Wrapf(err, errs.InvalidArgument, "task %q", t.Name).At(path)
		}
		if err := t.validateSchedule(kind); err != nil {
			return nil, errs.Wrapf(err, errs.InvalidArgument, "task %q", t.Name).At(path)
		}
		if t.Schedule != nil && t.Schedule.NextRun <= 0 {
			return nil, errs.Newf(errs.InvalidArgument, "task %q has no next run", t.Name).At(path)
		}
		if t.ID == "" {
			return nil, errs.Newf(errs.InvalidArgument, "task %q has no ID", t.Name).At(path)
		}
	}
	return list, nil
}

// Save 把任务列表写回文件。先写临时文件再改名，失败不留半截
func Save(path string, list []Task) error {
	if list == nil {
		list = []Task{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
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

// Add 追加一条任务，名字和已有的重复时报错。
// Source 和 Destination 转成绝对路径再落盘，任务换个目录执行还指向同一处
func Add(list []Task, t Task) ([]Task, error) {
	t, err := absTask(t)
	if err != nil {
		return nil, err
	}
	if err := Validate(t); err != nil {
		return nil, err
	}
	if Find(list, t.Name) >= 0 {
		return nil, errs.Newf(errs.InvalidArgument, "task %q already exists", t.Name)
	}
	t.ID = rand.Text()
	t.setNextRun(Task{})
	return append(list, t), nil
}

// Update 把 name 指向的任务换成 t，换之前重新校验；任务不存在或新名字和别的任务重复报错
func Update(list []Task, name string, t Task) ([]Task, error) {
	t, err := absTask(t)
	if err != nil {
		return nil, err
	}
	if err := Validate(t); err != nil {
		return nil, err
	}
	i := Find(list, name)
	if i < 0 {
		return nil, errs.Newf(errs.InvalidArgument, "task %q not found", name)
	}
	if j := Find(list, t.Name); j >= 0 && j != i {
		return nil, errs.Newf(errs.InvalidArgument, "task %q already exists", t.Name)
	}
	t.ID = list[i].ID
	t.setNextRun(list[i])
	list[i] = t
	return list, nil
}

// absTask 只归一化本地路径
func absTask(t Task) (Task, error) {
	var err error
	if t.TargetKind, err = normalizeTarget(t.TargetKind); err != nil {
		return Task{}, err
	}
	if strings.TrimSpace(t.Source) == "" || strings.TrimSpace(t.Destination) == "" {
		return Task{}, errs.Newf(errs.InvalidArgument, "task %q: source and destination are required", t.Name)
	}
	if t.Source, err = filepath.Abs(t.Source); err != nil {
		return Task{}, err
	}
	if t.TargetKind != TargetRemote {
		if t.Destination, err = filepath.Abs(t.Destination); err != nil {
			return Task{}, err
		}
	}
	return t, nil
}

// Remove 删掉一条任务，名字不存在时报错
func Remove(list []Task, name string) ([]Task, error) {
	i := Find(list, name)
	if i < 0 {
		return nil, errs.Newf(errs.InvalidArgument, "task %q not found", name)
	}
	return append(list[:i], list[i+1:]...), nil
}

// Find 返回任务的下标，没有时是 -1
func Find(list []Task, name string) int {
	for i, t := range list {
		if t.Name == name {
			return i
		}
	}
	return -1
}

// Validate 检查一条任务的必填项和路径关系
func Validate(t Task) error {
	if t.Name == "" {
		return errs.Newf(errs.InvalidArgument, "task name is empty")
	}
	if strings.TrimSpace(t.Source) == "" {
		return errs.Newf(errs.InvalidArgument, "task %q: source is empty", t.Name)
	}
	info, err := os.Stat(t.Source)
	if err != nil {
		return errs.Wrapf(err, errs.InvalidArgument, "task %q: source", t.Name)
	}
	if !info.IsDir() {
		return errs.Newf(errs.InvalidArgument, "task %q: source is not a directory", t.Name)
	}
	if strings.TrimSpace(t.Destination) == "" {
		return errs.Newf(errs.InvalidArgument, "task %q: destination is empty", t.Name)
	}
	kind, err := normalizeTarget(t.TargetKind)
	if err != nil {
		return err
	}
	if err := t.validateRetention(kind); err != nil {
		return err
	}
	if err := t.validateFilter(kind); err != nil {
		return err
	}
	if err := t.validateSchedule(kind); err != nil {
		return err
	}
	switch kind {
	case TargetArchive:
		return backup.CheckDestination(t.Destination, t.Source)
	case TargetLocal:
		return validateLocalDestination(t.Source, t.Destination)
	}
	return nil
}

func (t Task) validateFilter(kind TargetKind) error {
	if t.Filter == nil {
		return nil
	}
	if kind == TargetRemote {
		return errs.Newf(errs.InvalidArgument, "远程仓库暂不支持筛选")
	}
	return t.Filter.Validate()
}

// Scan 返回任务筛选后的节点，排除与读取失败分开记录
func (t Task) Scan() ([]backup.Entry, []string, []backup.Skip, error) {
	var f backup.Filter
	if t.Filter != nil {
		f = *t.Filter
	}
	return backup.ScanFiltered(t.Source, f)
}

func (t Task) validateRetention(kind TargetKind) error {
	if err := t.Retention.Validate(); err != nil {
		return err
	}
	if kind == TargetArchive && t.Retention.Value != 0 {
		return errs.Newf(errs.InvalidArgument, "单文件归档不支持版本保留策略")
	}
	return nil
}

func normalizeTarget(kind TargetKind) (TargetKind, error) {
	switch kind {
	case "", TargetArchive:
		return TargetArchive, nil
	case TargetLocal, TargetRemote:
		return kind, nil
	default:
		return "", errs.Newf(errs.InvalidArgument, "unknown target kind %q", kind)
	}
}

func validateLocalDestination(source, destination string) error {
	info, err := os.Stat(destination)
	if err != nil {
		return errs.Wrap(err, errs.InvalidArgument).At(destination)
	}
	if !info.IsDir() {
		return errs.Newf(errs.InvalidArgument, "repository target is not a directory").At(destination)
	}
	src, err := filepath.EvalSymlinks(source)
	if err != nil {
		return errs.Wrap(err, errs.InvalidArgument).At(source)
	}
	dst, err := filepath.EvalSymlinks(destination)
	if err != nil {
		return errs.Wrap(err, errs.InvalidArgument).At(destination)
	}
	src, err = filepath.Abs(src)
	if err != nil {
		return err
	}
	dst, err = filepath.Abs(dst)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(src, dst); err == nil && filepath.IsLocal(rel) {
		return errs.Newf(errs.InvalidArgument, "repository is inside the source directory").At(destination)
	}
	return nil
}
