package manager

import (
	"context"
	"errors"
	"io/fs"
	"time"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func (s *RemoteSession) startRepositoryBackup(t tasks.Task, algo backup.Algorithm, password string, spec jobSpec, run backupRun) (string, error) {
	if password == "" {
		return "", errs.Wrap(errors.New("请输入仓库口令解锁备份"), errs.InvalidArgument)
	}
	var store repository.EncryptedStore
	var err error
	switch {
	case run.recreateLocal:
		err = checkLocalRecreation(t)
	case t.TargetKind == tasks.TargetRemote:
		store, err = s.openRemote(spec.workspace, t.Destination)
	default:
		store, err = openLocalForBackup(t, spec.trigger == "manual")
	}
	if err != nil {
		return rejectBackup(spec, err)
	}
	return start(spec, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		if run.recreateLocal {
			local, err := recreateLocalRepository(ctx, t)
			if err != nil {
				return nil, err
			}
			store = local
		}
		var last backup.Progress
		excluded, skips, err := backup.PackRepository(ctx, store, t.Source, t.Filter, backup.PackOptions{
			Algorithm: algo, Password: password, RequireExistingRepository: spec.trigger != "manual", Progress: func(p backup.Progress) {
				last = p
				emit(p)
			}})
		result := &Result{Skipped: len(skips), Skips: skipInfos(skips), Excluded: excluded}
		err = repositoryBackupError(t, err)
		// 上传量只统计实际发往远端的块和清单。文件完全没变时也能新增一版，上传块数可以为零
		if remote, ok := store.(*repository.Remote); ok {
			result.UploadedBlocks = remote.UploadedBlocks
			result.UploadedManifests = remote.UploadedManifests
		}
		if err == nil {
			result.Files = last.DoneFiles
			result.Bytes = last.DoneBytes
		}
		result.applyRetention(ctx, store, t.Retention, password, err)
		if run.onResult != nil {
			run.onResult(t, err, result)
		}
		return result, err
	})
}

func repositoryBackupError(t tasks.Task, err error) error {
	if errors.Is(err, errs.ErrWrongPassword) {
		return errs.Wrap(errors.New("仓库口令无效，请重新解锁后重试"), errs.WrongPassword)
	}
	if t.TargetKind == tasks.TargetLocal {
		switch {
		case errors.Is(err, errs.ErrCorrupted):
			return localError(t.Destination, errs.Corrupted, "本地备份仓库已损坏")
		case errors.Is(err, fs.ErrPermission) && !errors.Is(err, errs.ErrPartialBackup):
			return localRepositoryPermission(t.Destination)
		}
	}
	return err
}

// 漏读文件时保留旧版，以免删掉这些文件最后一份完整备份。用户主动排除的文件不算漏读
func (r *Result) applyRetention(ctx context.Context, store repository.EncryptedStore, policy repository.Retention, password string, backupErr error) {
	if backupErr != nil || ctx.Err() != nil || r.Code != 0 || r.Skipped != 0 || len(r.Skips) != 0 || policy.Value == 0 {
		return
	}
	n, err := backup.ApplyRetention(ctx, store, policy, password, time.Now())
	r.ExpiredVersions = n
	if err != nil {
		// 此时新版已经提交，清理失败单独提示，避免让用户以为需要重新备份
		r.RetentionWarning = err.Error()
	}
}

// RepositoryRestoreOptions 指定仓库还原的目标、冲突策略和选择范围
type RepositoryRestoreOptions struct {
	Dst      string   `json:"dst"`
	Password string   `json:"password"`
	Conflict int      `json:"conflict"`
	Only     []string `json:"only"`
}

// DeleteRepositoryVersion 删除选定仓库的版本，作业运行时拒绝手动删除
func (s *RemoteSession) DeleteRepositoryVersion(path string, id repository.VersionID, password string) (backup.RepositoryDeleteResult, error) {
	if path == "" || password == "" {
		return backup.RepositoryDeleteResult{}, errs.ErrInvalidArgument
	}
	browseMu.Lock()
	defer browseMu.Unlock()
	if err := runningJobError(); err != nil {
		return backup.RepositoryDeleteResult{}, err
	}
	store, err := s.openRepository(s.Workspace(), path)
	if err != nil {
		return backup.RepositoryDeleteResult{}, err
	}
	return backup.DeleteRepositoryVersion(context.Background(), store, id, password)
}

// BrowseRepository 读取指定版本的文件清单
func BrowseRepository(path string, id repository.VersionID, password string) ([]backup.Record, error) {
	return (&RemoteSession{}).BrowseRepository(path, id, password)
}

// BrowseRepository 解密本地或远端版本的清单
func (s *RemoteSession) BrowseRepository(path string, id repository.VersionID, password string) ([]backup.Record, error) {
	if path == "" || id == "" || password == "" {
		return nil, errs.ErrInvalidArgument
	}
	store, err := s.openRepository(s.Workspace(), path)
	if err != nil {
		return nil, err
	}
	return backup.BrowseRepository(context.Background(), store, id, password)
}

// StartRepositoryVerify 启动指定仓库版本的校验作业
func StartRepositoryVerify(path string, id repository.VersionID, password string) (string, error) {
	return (&RemoteSession{}).StartRepositoryVerify(path, id, password)
}

// StartRepositoryVerify 从当前会话对应的仓库校验版本
func (s *RemoteSession) StartRepositoryVerify(path string, id repository.VersionID, password string) (string, error) {
	w := s.Workspace()
	if path == "" || id == "" || password == "" {
		return "", errs.ErrInvalidArgument
	}
	store, err := s.openRepository(w, path)
	if err != nil {
		return "", err
	}
	return start(jobSpec{workspace: w, kind: KindVerify, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		stats, err := backup.VerifyRepository(ctx, store, id, password, backup.VerifyOptions{Progress: emit})
		return &Result{Files: stats.Files, Bytes: stats.Bytes}, err
	})
}

// StartRepositoryRestore 启动仓库版本还原作业
func StartRepositoryRestore(path string, id repository.VersionID, opts RepositoryRestoreOptions) (string, error) {
	return (&RemoteSession{}).StartRepositoryRestore(path, id, opts)
}

// StartRepositoryRestore 从当前会话对应的仓库还原版本
func (s *RemoteSession) StartRepositoryRestore(path string, id repository.VersionID, opts RepositoryRestoreOptions) (string, error) {
	w := s.Workspace()
	if path == "" || id == "" || opts.Dst == "" || opts.Password == "" || opts.Conflict < int(backup.ConflictFail) || opts.Conflict > int(backup.ConflictRename) {
		return "", errs.ErrInvalidArgument
	}
	store, err := s.openRepository(w, path)
	if err != nil {
		return "", err
	}
	return start(jobSpec{workspace: w, kind: KindRestore, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		r, err := backup.RestoreRepository(ctx, store, id, opts.Dst, backup.RepositoryRestoreOptions{
			Password: opts.Password, Progress: emit, Conflict: backup.Conflict(opts.Conflict), Only: opts.Only,
		})
		return &Result{Files: r.Restored, Bytes: r.Bytes, Skipped: r.Skipped, Renamed: r.Renamed, Unsupported: r.Unsupported}, err
	})
}
