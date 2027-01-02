package backup

import (
	"context"
	"time"

	"client/internal/errs"
	"client/internal/repository"
)

// ApplyRetention 仅在完整版本发布后调用，返回已删除的版本数
func ApplyRetention(ctx context.Context, store repository.EncryptedStore, policy repository.Retention, password string, now time.Time) (int, error) {
	release, err := lockRepository(ctx, store)
	if err != nil {
		return 0, err
	}
	defer release()
	list, err := store.ListVersions(ctx)
	if err != nil {
		return 0, err
	}
	expired, err := policy.Expired(list, now)
	if err != nil || len(expired) == 0 {
		return 0, err
	}
	switch repo := store.(type) {
	case *repository.Local:
		return expireLocal(ctx, repo, list[0].ID, expired, password)
	case *repository.Remote:
		// 远端逐版删除，若第三次请求失败，只报告前两次已确认成功的删除
		for i, v := range expired {
			if err := repo.DeleteVersion(ctx, v.ID); err != nil {
				return i, err
			}
		}
		return len(expired), nil
	default:
		return 0, errs.ErrInvalidArgument
	}
}

func expireLocal(ctx context.Context, local *repository.Local, latest repository.VersionID, expired []repository.VersionInfo, password string) (int, error) {
	// 新版可能复用了磁盘上已损坏的块，先完整读回再淘汰旧版
	source, err := openRepositorySource(ctx, local, latest, password)
	if err != nil {
		return 0, err
	}
	if _, err := source.verify(nil); err != nil {
		return 0, err
	}
	targets := make(deletionSet)
	for _, info := range expired {
		v, err := local.ReadVersion(ctx, info.ID)
		if err != nil {
			return 0, err
		}
		if _, err := openRepositoryManifest(source.codec, v); err != nil {
			return 0, err
		}
		targets[info.ID] = v.BlockIDs
	}
	blocks, err := unreferencedBlocks(ctx, local, source.codec, targets)
	if err != nil {
		return 0, err
	}
	// 两个过期版本可能共用一块。前几次只删清单，等最后一份也删除后才能一起回收这些块
	for i, v := range expired[:len(expired)-1] {
		if _, err := local.RemoveVersion(ctx, v.ID, nil); err != nil {
			return i, err
		}
	}
	last := len(expired) - 1
	removed, err := local.RemoveVersion(ctx, expired[last].ID, blocks)
	if removed {
		return len(expired), err
	}
	return last, err
}
