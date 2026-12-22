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

// StartRepositoryRestore 从本地仓库启动整版还原
func StartRepositoryRestore(path string, id repository.VersionID, dst, password string) (string, error) {
	if path == "" || id == "" || dst == "" || password == "" {
		return "", errs.ErrInvalidArgument
	}
	return start(jobSpec{kind: KindRestore, archive: path}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		local, err := repository.OpenLocal(path)
		if err != nil {
			return nil, err
		}
		r, err := backup.RestoreRepository(ctx, local, id, dst, backup.RepositoryRestoreOptions{Password: password, Progress: emit})
		return &Result{Files: r.Restored, Bytes: r.Bytes, Unsupported: r.Unsupported}, err
	})
}
