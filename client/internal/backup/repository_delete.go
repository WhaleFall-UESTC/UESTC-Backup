package backup

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"

	"client/internal/errs"
	"client/internal/repository"
)

// RepositoryDeleteResult 标识已删除的版本及回收受阻时的提示
type RepositoryDeleteResult struct {
	ID      repository.VersionID `json:"id"`
	Warning string               `json:"warning,omitempty"`
}

// DeleteRepositoryVersion 删除选定版本，只回收已确认没有其他引用的块
func DeleteRepositoryVersion(ctx context.Context, store repository.EncryptedStore, id repository.VersionID, password string) (RepositoryDeleteResult, error) {
	if err := repository.ValidateVersionID(id); err != nil {
		return RepositoryDeleteResult{}, err
	}
	release, err := lockRepository(ctx, store)
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	defer release()
	target, err := store.ReadVersion(ctx, id)
	if errors.Is(err, fs.ErrNotExist) {
		return RepositoryDeleteResult{}, errs.Newf(errs.InvalidArgument, "所选版本已不存在，请刷新仓库")
	}
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	// 手动删除前先用仓库口令解开所选版本的清单，口令错误或清单损坏时到此为止
	codec, err := store.Unlock(ctx, password, false)
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	if _, err := openRepositoryManifest(codec, target); err != nil {
		return RepositoryDeleteResult{}, err
	}

	switch repo := store.(type) {
	case *repository.Remote:
		// 只请求删除版本，具体能释放哪些块由服务端比对其他版本后决定
		if err := repo.DeleteVersion(ctx, id); err != nil {
			return RepositoryDeleteResult{}, err
		}
		return RepositoryDeleteResult{ID: id}, nil
	case *repository.Local:
		return deleteLocalVersion(ctx, repo, codec, target)
	default:
		return RepositoryDeleteResult{}, errs.ErrInvalidArgument
	}
}

func deleteLocalVersion(ctx context.Context, local *repository.Local, codec *repository.Codec, target repository.Version) (RepositoryDeleteResult, error) {
	id := target.Info.ID
	blocks, scanErr := unreferencedBlocks(ctx, local, codec, deletionSet{id: target.BlockIDs})
	result := RepositoryDeleteResult{ID: id}
	if scanErr != nil {
		result.Warning = "无法确认其余版本的块引用，已保留数据块。"
	}
	removed, err := local.RemoveVersion(ctx, id, blocks)
	if !removed {
		return RepositoryDeleteResult{}, err
	}
	if err != nil {
		result.Warning = "数据块清理中断，未清理的数据块已保留。"
	}
	return result, nil
}

// 只收集通过清单认证的待删版本的引用
type deletionSet map[repository.VersionID][]repository.BlockID

func unreferencedBlocks(ctx context.Context, local *repository.Local, codec *repository.Codec, targets deletionSet) ([]repository.BlockID, error) {
	versions, err := local.ListVersions(ctx)
	if err != nil {
		return nil, err
	}
	candidates := make(map[repository.BlockID]bool)
	// 先把待删版本用过的块列为候选，再逐一划掉保留版本仍在用的块
	for _, blocks := range targets {
		for _, id := range blocks {
			candidates[id] = true
		}
	}
	for _, info := range versions {
		if _, deleting := targets[info.ID]; deleting {
			continue
		}
		version, err := local.ReadVersion(ctx, info.ID)
		if err != nil {
			return nil, err
		}
		if _, err := openRepositoryManifest(codec, version); err != nil {
			return nil, err
		}
		for _, id := range version.BlockIDs {
			delete(candidates, id)
		}
	}
	return slices.Sorted(maps.Keys(candidates)), ctx.Err()
}
