package manager

import (
	"context"
	"errors"
	"time"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func (s *RemoteSession) startRepositoryBackup(t tasks.Task, algo backup.Algorithm, password string) (string, error) {
	if password == "" {
		return "", errs.Wrap(errors.New("请输入仓库口令解锁备份"), errs.InvalidArgument)
	}
	var store repository.EncryptedStore
	if t.TargetKind == tasks.TargetLocal {
		local, err := repository.OpenLocal(t.Destination)
		if err != nil {
			return "", err
		}
		store = local
	}
	return start(jobSpec{kind: KindBackup, taskID: t.ID, task: t.Name, archive: t.Destination}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		target := store
		if t.TargetKind == tasks.TargetRemote {
			remote, err := s.openRemote(ctx, t.Destination)
			if err != nil {
				return nil, err
			}
			target = remote
		}
		var last backup.Progress
		skips, err := backup.BackupRepository(ctx, target, t.Source, backup.PackOptions{Algorithm: algo, Password: password, Progress: func(p backup.Progress) {
			last = p
			emit(p)
		}})
		result := &Result{Skipped: len(skips), Skips: skipInfos(skips)}
		if remote, ok := target.(*repository.Remote); ok {
			if errors.Is(err, errs.ErrWrongPassword) {
				err = errs.Wrap(errors.New("仓库口令无效，请重新解锁后重试"), errs.WrongPassword)
			}
			result.UploadedBlocks = remote.UploadedBlocks
			result.UploadedManifests = remote.UploadedManifests
		}
		if err == nil {
			result.Files = last.DoneFiles
			result.Bytes = last.DoneBytes
		}
		result.applyRetention(ctx, target, t.Retention, password, err)
		return result, err
	})
}

// 主动排除不算漏读，清理失败也不改变已经提交的备份结果
func (r *Result) applyRetention(ctx context.Context, store repository.EncryptedStore, policy repository.Retention, password string, backupErr error) {
	if backupErr != nil || ctx.Err() != nil || r.Code != 0 || r.Skipped != 0 || len(r.Skips) != 0 || policy.Value == 0 {
		return
	}
	n, err := backup.ApplyRetention(ctx, store, policy, password, time.Now())
	r.ExpiredVersions = n
	if err != nil {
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
	store, err := s.openRepository(path)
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
	store, err := s.openRepository(path)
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
	if path == "" || id == "" || password == "" {
		return "", errs.ErrInvalidArgument
	}
	store, err := s.openRepository(path)
	if err != nil {
		return "", err
	}
	return start(jobSpec{kind: KindVerify, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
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
	if path == "" || id == "" || opts.Dst == "" || opts.Password == "" || opts.Conflict < int(backup.ConflictFail) || opts.Conflict > int(backup.ConflictRename) {
		return "", errs.ErrInvalidArgument
	}
	store, err := s.openRepository(path)
	if err != nil {
		return "", err
	}
	return start(jobSpec{kind: KindRestore, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		r, err := backup.RestoreRepository(ctx, store, id, opts.Dst, backup.RepositoryRestoreOptions{
			Password: opts.Password, Progress: emit, Conflict: backup.Conflict(opts.Conflict), Only: opts.Only,
		})
		return &Result{Files: r.Restored, Bytes: r.Bytes, Skipped: r.Skipped, Renamed: r.Renamed, Unsupported: r.Unsupported}, err
	})
}
