package manager

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

// RecreateLocalRepository 在确认后为仍缺失的目标建仓并启动手动备份
func (s *Scheduler) RecreateLocalRepository(id, destination, password string, saveCredential bool) (string, error) {
	if saveCredential && s.credentials == nil {
		return "", errs.Newf(errs.InvalidArgument, "当前系统不支持保存自动备份口令")
	}
	session := s.remote.scheduleSession()
	list, err := session.workspace.ListTasks()
	if err != nil {
		return "", err
	}
	for _, task := range list {
		if task.ID != id || task.TargetKind != tasks.TargetLocal || task.Destination != destination {
			continue
		}
		run := s.manualRun(session, password, saveCredential)
		claim := run.claim
		run.claim = func() error {
			if err := claim(); err != nil {
				return err
			}
			return session.workspace.claimTask(task, nil)
		}
		run.recreateLocal = true
		return s.remote.startTaskBackup(task, password, run)
	}
	return "", errs.Newf(errs.InvalidArgument, "备份任务已变更，请重试")
}

func openLocalForBackup(t tasks.Task, manual bool) (*repository.Local, error) {
	store, err := repository.OpenLocal(t.Destination)
	if err == nil {
		return store, nil
	}
	if errors.Is(err, fs.ErrPermission) {
		return nil, localRepositoryPermission(t.Destination)
	}
	info, err := os.Lstat(t.Destination)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := checkLocalRecreation(t); err != nil {
			return nil, err
		}
		if manual {
			return nil, errs.New(errs.LocalRepositoryMissing).At(t.Destination)
		}
		return nil, localError(t.Destination, errs.IO, "找不到本地备份仓库，请检查磁盘连接和文件夹位置")
	case err != nil:
		return nil, localRepositoryUnavailable(t.Destination, err)
	case !info.IsDir():
		return nil, localRepositoryOccupied(t.Destination)
	default:
		return nil, localError(t.Destination, errs.Corrupted, "本地备份仓库已损坏")
	}
}

func checkLocalRecreation(t tasks.Task) error {
	_, err := os.Lstat(t.Destination)
	if err == nil {
		return localRepositoryOccupied(t.Destination)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return localRepositoryUnavailable(t.Destination, err)
	}
	parent, err := os.Stat(filepath.Dir(t.Destination))
	if err != nil || !parent.IsDir() {
		return localRepositoryUnavailable(t.Destination, err)
	}
	if err := canReadSource(t.Source); err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return localError(t.Source, errs.InvalidArgument, "找不到备份源目录")
		case errors.Is(err, fs.ErrPermission):
			return localError(t.Source, errs.IO, "没有权限读取备份源目录")
		default:
			return localError(t.Source, errs.IO, "无法打开备份源目录")
		}
	}
	return tasks.Validate(t)
}

func canReadSource(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.ReadDir(1)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func recreateLocalRepository(ctx context.Context, t tasks.Task) (*repository.Local, error) {
	if err := checkLocalRecreation(t); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	store, err := repository.CreateLocal(t.Destination)
	if errors.Is(err, fs.ErrExist) {
		return nil, localRepositoryOccupied(t.Destination)
	}
	if err != nil {
		return nil, localRepositoryUnavailable(t.Destination, err)
	}
	return store, nil
}

func localRepositoryOccupied(path string) error {
	return localError(path, errs.TargetNotEmpty, "本地备份仓库位置已被占用，请重试")
}

func localRepositoryPermission(path string) error {
	return localError(path, errs.IO, "没有权限访问本地备份仓库")
}

func localRepositoryUnavailable(path string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return localRepositoryPermission(path)
	}
	if volume := filepath.VolumeName(path); volume != "" {
		if _, err := os.Stat(volume + string(filepath.Separator)); err != nil {
			if errors.Is(err, fs.ErrPermission) {
				return localRepositoryPermission(path)
			}
			return localError(path, errs.IO, "本地备份磁盘不可用，请检查磁盘连接")
		}
	}
	return localError(path, errs.IO, "无法访问本地备份仓库，请检查磁盘连接和文件夹位置")
}

func localError(path string, code errs.Code, message string) error {
	return errs.Wrap(errors.New(message), code).At(path)
}
