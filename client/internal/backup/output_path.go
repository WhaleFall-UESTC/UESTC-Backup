package backup

import (
	"fmt"
	"os"
	"path/filepath"
)

// ResolveOutputDirectory 解析现有父目录的符号链接，并保留尚未创建的路径部分
func ResolveOutputDirectory(dir string) (string, error) {
	parent, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	var suffix string
	for {
		_, err := os.Lstat(parent)
		if err == nil {
			break
		}
		next := filepath.Dir(parent)
		if !os.IsNotExist(err) || next == parent {
			return "", err
		}
		suffix = filepath.Join(filepath.Base(parent), suffix)
		parent = next
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q 不是目录", parent)
	}
	return filepath.Join(resolved, suffix), nil
}
