package repository

import (
	"context"
	"os"
)

// LockOperation 串行化同一仓库的备份、删除和数据读取，关闭句柄即释放锁
func (l *Local) LockOperation(ctx context.Context) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(l.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	// 仓库标记在初始化后一直保留，各路径别名锁定同一文件
	f, err := root.Open(localMarker)
	if err != nil {
		return nil, err
	}
	if err := lockOperation(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
