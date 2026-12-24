package repository

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"client/internal/errs"
)

// ValidateVersionID 检查待删版本 ID 的格式
func ValidateVersionID(id VersionID) error {
	if !validID(string(id), 32) {
		return errs.Newf(errs.InvalidArgument, "无效的版本 ID %q", id)
	}
	return nil
}

// RemoveVersion 先下架版本，再回收调用方在同一把仓库锁下确认的候选块
func (l *Local) RemoveVersion(ctx context.Context, id VersionID, blocks []BlockID) (bool, error) {
	if err := ValidateVersionID(id); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(l.path)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()

	if err := removeRegular(ctx, root, "versions", string(id)+".json"); err != nil {
		return false, err
	}
	for _, block := range blocks {
		if !validID(string(block), 64) {
			return true, fmt.Errorf("无效的块 ID %q", block)
		}
		if err := removeRegular(ctx, root, "blocks", string(block)); err != nil {
			return true, err
		}
	}
	return true, nil
}

func removeRegular(ctx context.Context, root *os.Root, dir, name string) error {
	directory, err := root.Lstat(dir)
	if err != nil {
		return err
	}
	if !directory.IsDir() {
		return fmt.Errorf("无效的仓库目录 %q", dir)
	}
	path := filepath.Join(dir, name)
	st, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("无效的仓库文件 %q", path)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return root.Remove(path)
}
