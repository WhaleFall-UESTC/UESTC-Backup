package repository

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const localMarker = ".uestc-backup-v1"

// Local 保存已打开的 v1 仓库目录
type Local struct {
	path string
}

// Path 返回仓库的绝对路径
func (l *Local) Path() string { return l.path }

// InitLocal 在已有空目录中初始化仓库，或重开同版本仓库
func InitLocal(dir string) (*Local, error) {
	local, err := localDirectory(dir)
	if err != nil {
		return nil, err
	}
	marker := filepath.Join(local.path, localMarker)
	entries, err := os.ReadDir(local.path)
	if err != nil {
		return nil, err
	}
	if len(entries) != 0 {
		existing, err := OpenLocal(local.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("所选文件夹已有内容，无法在这里新建备份。请新建或选择一个空文件夹。")
		}
		return existing, err
	}
	if err := createLocalMarker(marker); errors.Is(err, fs.ErrExist) {
		return OpenLocal(local.path)
	} else if err != nil {
		return nil, err
	}
	return local, nil
}

// CreateLocal 仅在目标目录不存在时创建仓库
func CreateLocal(dir string) (*Local, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		return nil, err
	}
	if err := createLocalMarker(filepath.Join(path, localMarker)); err != nil {
		return nil, err
	}
	return &Local{path: path}, nil
}

func createLocalMarker(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

// OpenLocal 只读检查现有目录的仓库标记
func OpenLocal(dir string) (*Local, error) {
	local, err := localDirectory(dir)
	if err != nil {
		return nil, err
	}
	marker := filepath.Join(local.path, localMarker)
	info, err := os.Lstat(marker)
	if err != nil {
		return nil, fmt.Errorf("无法读取本地仓库标记: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != 0 {
		return nil, fmt.Errorf("无效的本地仓库标记 %q", marker)
	}
	return local, nil
}

func localDirectory(dir string) (*Local, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("本地仓库目录为空")
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q 不是本地仓库目录", path)
	}
	return &Local{path: path}, nil
}

// ListVersions 从磁盘读取已提交版本，损坏的记录会中止读取
func (l *Local) ListVersions(ctx context.Context) ([]VersionInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := filepath.Join(l.path, "versions")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	list := make([]VersionInfo, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		version, err := readLocalVersion(dir, entry)
		if err != nil {
			return nil, fmt.Errorf("无效的仓库版本 %q: %w", name, err)
		}
		list = append(list, version.Info)
	}
	sortVersions(list)
	return list, nil
}

func readLocalVersion(dir string, entry fs.DirEntry) (Version, error) {
	name := entry.Name()
	id := strings.TrimSuffix(name, ".json")
	if !entry.Type().IsRegular() || !validID(id, 32) {
		return Version{}, errors.New("版本文件名或类型不合法")
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = f.Close() }()
	var version Version
	const maxVersionRecord = 160 << 20
	limited := &io.LimitedReader{R: f, N: maxVersionRecord + 1}
	dec := json.NewDecoder(limited)
	if err := dec.Decode(&version); err != nil {
		return Version{}, err
	}
	if _, err := dec.Token(); err != io.EOF || limited.N == 0 {
		return Version{}, errors.New("版本记录后有额外数据")
	}
	if string(version.Info.ID) != id || version.Info.CreatedAt.IsZero() {
		return Version{}, errors.New("版本 ID 或创建时间不合法")
	}
	for _, block := range version.BlockIDs {
		if !validID(string(block), 64) {
			return Version{}, fmt.Errorf("无效的块 ID %q", block)
		}
	}
	version.Info.CreatedAt = version.Info.CreatedAt.UTC()
	version.BlockIDs = sortedBlocks(version.BlockIDs)
	return version, nil
}

func validID(id string, length int) bool {
	if len(id) != length || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func sortVersions(list []VersionInfo) {
	slices.SortFunc(list, func(a, b VersionInfo) int {
		if order := b.CreatedAt.Compare(a.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
}
