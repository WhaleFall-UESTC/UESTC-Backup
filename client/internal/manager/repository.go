package manager

import (
	"context"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func startRepositoryBackup(t tasks.Task, algo backup.Algorithm, password string) (string, error) {
	if password == "" {
		return "", errs.Newf(errs.InvalidArgument, "请输入仓库口令")
	}
	return start(jobSpec{kind: KindBackup, taskID: t.ID, task: t.Name, archive: t.Destination}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		local, err := repository.OpenLocal(t.Destination)
		if err != nil {
			return nil, err
		}
		var last backup.Progress
		skips, err := backup.BackupRepository(ctx, local, t.Source, backup.PackOptions{Algorithm: algo, Password: password, Progress: func(p backup.Progress) {
			last = p
			emit(p)
		}})
		result := &Result{Skipped: len(skips), Skips: skipInfos(skips)}
		if err == nil {
			result.Files = last.DoneFiles
			result.Bytes = last.DoneBytes
		}
		return result, err
	})
}

// RepositoryRestoreOptions 指定仓库还原的目标、冲突策略和选择范围
type RepositoryRestoreOptions struct {
	Dst      string   `json:"dst"`
	Password string   `json:"password"`
	Conflict int      `json:"conflict"`
	Only     []string `json:"only"`
}

// DeleteRepositoryVersion 删除本地仓库中的指定版本
func DeleteRepositoryVersion(path string, id repository.VersionID, password string) (backup.RepositoryDeleteResult, error) {
	if path == "" || password == "" {
		return backup.RepositoryDeleteResult{}, errs.ErrInvalidArgument
	}
	browseMu.Lock()
	defer browseMu.Unlock()
	if err := runningJobError(); err != nil {
		return backup.RepositoryDeleteResult{}, err
	}
	local, err := repository.OpenLocal(path)
	if err != nil {
		return backup.RepositoryDeleteResult{}, err
	}
	return backup.DeleteRepositoryVersion(context.Background(), local, id, password)
}

// BrowseRepository 读取指定版本的文件清单
func BrowseRepository(path string, id repository.VersionID, password string) ([]backup.Record, error) {
	if path == "" || id == "" || password == "" {
		return nil, errs.ErrInvalidArgument
	}
	local, err := repository.OpenLocal(path)
	if err != nil {
		return nil, err
	}
	return backup.BrowseRepository(context.Background(), local, id, password)
}

// StartRepositoryVerify 启动指定仓库版本的校验作业
func StartRepositoryVerify(path string, id repository.VersionID, password string) (string, error) {
	if path == "" || id == "" || password == "" {
		return "", errs.ErrInvalidArgument
	}
	return start(jobSpec{kind: KindVerify, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		local, err := repository.OpenLocal(path)
		if err != nil {
			return nil, err
		}
		stats, err := backup.VerifyRepository(ctx, local, id, password, backup.VerifyOptions{Progress: emit})
		return &Result{Files: stats.Files, Bytes: stats.Bytes}, err
	})
}

// StartRepositoryRestore 启动仓库版本还原作业
func StartRepositoryRestore(path string, id repository.VersionID, opts RepositoryRestoreOptions) (string, error) {
	if path == "" || id == "" || opts.Dst == "" || opts.Password == "" || opts.Conflict < int(backup.ConflictFail) || opts.Conflict > int(backup.ConflictRename) {
		return "", errs.ErrInvalidArgument
	}
	return start(jobSpec{kind: KindRestore, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		local, err := repository.OpenLocal(path)
		if err != nil {
			return nil, err
		}
		r, err := backup.RestoreRepository(ctx, local, id, opts.Dst, backup.RepositoryRestoreOptions{
			Password: opts.Password, Progress: emit, Conflict: backup.Conflict(opts.Conflict), Only: opts.Only,
		})
		return &Result{Files: r.Restored, Bytes: r.Bytes, Skipped: r.Skipped, Renamed: r.Renamed, Unsupported: r.Unsupported}, err
	})
}
