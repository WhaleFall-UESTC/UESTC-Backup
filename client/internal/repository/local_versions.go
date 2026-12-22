package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// ReadVersion 读取已提交的版本和去重排序后的引用集合
func (l *Local) ReadVersion(ctx context.Context, id VersionID) (Version, error) {
	if err := ctx.Err(); err != nil {
		return Version{}, err
	}
	if !validID(string(id), 32) {
		return Version{}, fmt.Errorf("无效的版本 ID %q", id)
	}
	dir := filepath.Join(l.path, "versions")
	path := filepath.Join(dir, string(id)+".json")
	st, err := os.Lstat(path)
	if err != nil {
		return Version{}, err
	}
	return readLocalVersion(dir, fs.FileInfoToDirEntry(st))
}

// CommitVersion 在全部引用可读后发布版本
func (l *Local) CommitVersion(ctx context.Context, v Version) error {
	if !validID(string(v.Info.ID), 32) || v.Info.CreatedAt.IsZero() {
		return errors.New("版本 ID 或创建时间不合法")
	}
	v.BlockIDs = sortedBlocks(v.BlockIDs)
	v.Info.CreatedAt = v.Info.CreatedAt.UTC()
	missing, err := l.MissingBlocks(ctx, v.BlockIDs)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("版本缺少块 %s: %w", missing[0], fs.ErrNotExist)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	path := filepath.Join(l.path, "versions", string(v.Info.ID)+".json")
	err = publishLocalFile(ctx, path, bytes.NewReader(data))
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	prior, readErr := l.ReadVersion(ctx, v.Info.ID)
	if readErr != nil {
		return readErr
	}
	if prior.Info.CreatedAt.Equal(v.Info.CreatedAt) && slices.Equal(prior.BlockIDs, v.BlockIDs) && bytes.Equal(prior.Manifest, v.Manifest) {
		return nil
	}
	return fmt.Errorf("版本 %s 已存在且内容不同: %w", v.Info.ID, fs.ErrExist)
}
