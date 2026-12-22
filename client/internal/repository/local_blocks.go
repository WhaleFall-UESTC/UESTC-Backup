package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

var _ Store = (*Local)(nil)

// MissingBlocks 返回去重排序后的缺块列表
func (l *Local) MissingBlocks(ctx context.Context, ids []BlockID) ([]BlockID, error) {
	missing := make([]BlockID, 0)
	for _, id := range sortedBlocks(ids) {
		f, err := l.OpenBlock(ctx, id)
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	return missing, ctx.Err()
}

func sortedBlocks(ids []BlockID) []BlockID {
	ordered := append([]BlockID{}, ids...)
	slices.Sort(ordered)
	return slices.Compact(ordered)
}

// PutBlock 保留同一 ID 首次发布的完整块
func (l *Local) PutBlock(ctx context.Context, id BlockID, src io.Reader) error {
	if !validID(string(id), 64) {
		return fmt.Errorf("无效的块 ID %q", id)
	}
	path := filepath.Join(l.path, "blocks", string(id))
	err := publishLocalFile(ctx, path, src)
	if errors.Is(err, fs.ErrExist) {
		f, err := l.OpenBlock(ctx, id)
		if err != nil {
			return err
		}
		return f.Close()
	}
	return err
}

// OpenBlock 打开已发布的块
func (l *Local) OpenBlock(ctx context.Context, id BlockID) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validID(string(id), 64) {
		return nil, fmt.Errorf("无效的块 ID %q", id)
	}
	path := filepath.Join(l.path, "blocks", string(id))
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("无效的块文件 %q", id)
	}
	return os.Open(path)
}

type localReader struct {
	ctx context.Context
	io.Reader
}

func (r localReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func publishLocalFile(ctx context.Context, path string, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return &fs.PathError{Op: "publish", Path: path, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = io.Copy(f, localReader{ctx, src})
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// 硬链接在 Windows 与 Linux 上都不会替换先发布的文件
	return os.Link(f.Name(), path)
}
