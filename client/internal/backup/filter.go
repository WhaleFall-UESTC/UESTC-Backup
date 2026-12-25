package backup

import (
	"io/fs"
	"os"
	"path"
	"strings"

	"client/internal/errs"
)

// Filter 目录和文件名通配符规则，排除优先，同类包含规则取并集
type Filter struct {
	IncludeDirs  []string `json:"include_dirs,omitempty"`
	ExcludeDirs  []string `json:"exclude_dirs,omitempty"`
	IncludeFiles []string `json:"include_files,omitempty"`
	ExcludeFiles []string `json:"exclude_files,omitempty"`
}

// Validate 校验通配符语法，目录路径使用正斜杠
func (f Filter) Validate() error {
	for _, group := range [][]string{f.IncludeDirs, f.ExcludeDirs, f.IncludeFiles, f.ExcludeFiles} {
		for _, pattern := range group {
			if _, err := path.Match(pattern, ""); err != nil || pattern == "" {
				return errs.Newf(errs.InvalidArgument, "无效筛选规则 %q", pattern)
			}
		}
	}
	return nil
}

// ScanFiltered 在读取节点信息前排除不需要的节点，保留入选节点的祖先目录
func ScanFiltered(root string, f Filter) ([]Entry, []string, []Skip, error) {
	if len(f.IncludeDirs)+len(f.ExcludeDirs)+len(f.IncludeFiles)+len(f.ExcludeFiles) == 0 {
		entries, skips, err := Scan(root)
		return entries, nil, skips, err
	}
	if err := f.Validate(); err != nil {
		return nil, nil, nil, err
	}
	if err := checkScanRoot(root); err != nil {
		return nil, nil, nil, err
	}
	var excluded []string
	entries, skips, err := scanFSWhere(os.DirFS(root), root, func(name string, d fs.DirEntry) bool {
		remove := matches(f.ExcludeDirs, name) && d.IsDir()
		if !d.IsDir() {
			remove = !f.inDirectory(path.Dir(name)) || matches(f.ExcludeFiles, path.Base(name)) ||
				(len(f.IncludeFiles) != 0 && !matches(f.IncludeFiles, path.Base(name)))
		}
		if remove {
			excluded = append(excluded, name)
		}
		return remove
	})
	if err != nil {
		return nil, nil, nil, err
	}
	// 目录包含规则可能只匹配深层目录，其未直接命中的祖先仍须写入归档
	keep := make(map[string]bool)
	for _, entry := range entries {
		if entry.Kind != KindDir || f.inDirectory(entry.Path) {
			for name := entry.Path; name != "."; name = path.Dir(name) {
				if keep[name] {
					break
				}
				keep[name] = true
			}
		}
	}
	selected := entries[:0]
	for _, entry := range entries {
		if keep[entry.Path] {
			selected = append(selected, entry)
		} else {
			excluded = append(excluded, entry.Path)
		}
	}
	return selected, excluded, skips, nil
}

func (f Filter) inDirectory(name string) bool {
	if len(f.IncludeDirs) == 0 {
		return true
	}
	for ; name != "."; name = path.Dir(name) {
		if matches(f.IncludeDirs, name) {
			return true
		}
	}
	return false
}

func matches(patterns []string, name string) bool {
	for _, pattern := range patterns {
		candidate := name
		if !strings.ContainsRune(pattern, '/') {
			candidate = path.Base(name)
		}
		if ok, _ := path.Match(pattern, candidate); ok {
			return true
		}
	}
	return false
}
