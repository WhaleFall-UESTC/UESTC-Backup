package backup

import (
	"context"
	"errors"
	"io/fs"

	"client/internal/errs"
	"client/internal/repository"
)

// RepositoryDeleteResult 标识已删除的版本及回收受阻时的提示
type RepositoryDeleteResult struct {
	ID      repository.VersionID `json:"id"`
	Warning string               `json:"warning,omitempty"`
}

// DeleteRepositoryVersion 删除选定版本，只回收已确认没有其他引用的块
func DeleteRepositoryVersion(ctx context.Context, local *repository.Local, id repository.VersionID, password string) (RepositoryDeleteResult, error) {
	if err := repository.ValidateVersionID(id); err != nil {
		return RepositoryDeleteResult{}, err
	}
	lock, err := local.LockOperation(ctx)
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	defer func() { _ = lock.Close() }()
	target, err := local.ReadVersion(ctx, id)
	if errors.Is(err, fs.ErrNotExist) {
		return RepositoryDeleteResult{}, errs.Newf(errs.InvalidArgument, "所选版本已不存在，请刷新仓库")
	}
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	codec, err := local.Unlock(ctx, password, false)
	if err != nil {
		return RepositoryDeleteResult{}, err
	}
	if _, err := openRepositoryManifest(codec, target); err != nil {
		return RepositoryDeleteResult{}, err
	}

	blocks, scanErr := unreferencedBlocks(ctx, local, codec, target)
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

func unreferencedBlocks(ctx context.Context, local *repository.Local, codec *repository.Codec, target repository.Version) ([]repository.BlockID, error) {
	versions, err := local.ListVersions(ctx)
	if err != nil {
		return nil, err
	}
	candidates := make(map[repository.BlockID]bool)
	for _, id := range target.BlockIDs {
		candidates[id] = true
	}
	for _, info := range versions {
		if info.ID == target.Info.ID {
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
	var blocks []repository.BlockID
	for _, id := range target.BlockIDs {
		if candidates[id] {
			blocks = append(blocks, id)
		}
	}
	return blocks, ctx.Err()
}
