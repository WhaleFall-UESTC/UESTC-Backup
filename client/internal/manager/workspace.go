package manager

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"client/internal/errs"
	"client/internal/tasks"
)

// Workspace 由登录会话选定，零值只读写游客目录。服务端为每个账号分配一个不会随改名变化的私有仓库
type Workspace struct {
	target string
}

// Workspace 取当前账号的存储位置，调用者不能通过任务参数指定其他账号
func (s *RemoteSession) Workspace() Workspace {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workspace
}

// TaskWorkspace 在同一次登录下校验远端目标并选定保存目录
func (s *RemoteSession) TaskWorkspace(ctx context.Context, task tasks.Task) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 远端任务需先核对仓库归属。本地任务也按当前账号分开保存，只有未登录时才写入游客目录
	if task.TargetKind == tasks.TargetRemote {
		targets, err := s.list(ctx)
		if err != nil {
			return Workspace{}, err
		}
		if !slices.Contains(targets, task.Destination) {
			return Workspace{}, errs.Newf(errs.RemoteLoginRequired, "当前账号无权使用该仓库，请重新登录并选择仓库")
		}
	}
	return s.workspace, nil
}

func (w Workspace) path(name string) (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	key := "guest"
	if w.target != "" {
		// 仓库地址含有斜杠，取摘要可得到固定的目录名。账号改名后仍能找到原来的任务和历史
		key = fmt.Sprintf("%x", sha256.Sum256([]byte(w.target)))
	}
	return filepath.Join(dir, "profiles", key, name), nil
}

// 旧文件没有账号字段，只能根据服务端列出的仓库确认归属。保留原文件，最后写任务文件标记迁移完成
func (w Workspace) importLegacy(targets []string) error {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	path, err := w.TasksPath()
	if err != nil {
		return err
	}
	// 即使新文件里的任务已经删光，也不能再从旧文件导入，否则已删任务会重新出现
	if _, err = os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	old, err := tasks.Load(filepath.Join(dir, "tasks.json"))
	if err != nil {
		return errors.New("旧任务文件无法读取，原文件已保留")
	}
	var owned []tasks.Task
	for _, task := range old {
		// 旧的本地任务没有可核实的账号标识，自动迁移只能认领目标仓库匹配的远端任务
		if task.TargetKind == tasks.TargetRemote && slices.Contains(targets, task.Destination) {
			owned = append(owned, task)
		}
	}
	if err := w.importHistory(dir, targets); err != nil {
		return err
	}
	if len(old) == 0 {
		return nil
	}
	return saveTasks(path, owned)
}

func (w Workspace) importHistory(dir string, targets []string) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	path, err := w.HistoryPath()
	if err != nil {
		return err
	}
	if _, err = os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	runs, err := loadHistory(filepath.Join(dir, "history.json"))
	if err != nil {
		return errors.New("旧运行记录无法读取，原文件已保留")
	}
	runs = slices.DeleteFunc(runs, func(r RunRecord) bool { return !slices.Contains(targets, r.Archive) })
	if len(runs) == 0 {
		return nil
	}
	return saveHistory(path, runs)
}

// Owns 判断是否应向当前窗口转发这次进度
func (w Workspace) Owns(s Snapshot) bool { return w == s.workspace }

// Target 用于前端丢弃切换账号前已发出的事件，游客返回空串
func (w Workspace) Target() string { return w.target }
