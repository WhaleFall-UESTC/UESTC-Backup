package backup

import (
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"client/internal/errs"
)

// Filter 组合路径、目录、文件名和文件属性，排除优先
type Filter struct {
	IncludeDirs  []string `json:"include_dirs,omitempty"`
	ExcludeDirs  []string `json:"exclude_dirs,omitempty"`
	IncludeFiles []string `json:"include_files,omitempty"`
	ExcludeFiles []string `json:"exclude_files,omitempty"`
	IncludePaths []string `json:"include_paths,omitempty"`
	ExcludePaths []string `json:"exclude_paths,omitempty"`
	MinBytes     *int64   `json:"min_bytes,omitempty"`
	MaxBytes     *int64   `json:"max_bytes,omitempty"`
	ModifiedFrom string   `json:"modified_from,omitempty"`
	ModifiedTo   string   `json:"modified_to,omitempty"`
}

// Validate 校验通配符、相对路径及大小和时间范围
func (f Filter) Validate() error {
	if err := f.validatePatterns(); err != nil {
		return err
	}
	_, _, err := f.bounds()
	return err
}

func (f Filter) validatePatterns() error {
	for _, group := range [][]string{f.IncludeDirs, f.ExcludeDirs, f.IncludeFiles, f.ExcludeFiles, f.IncludePaths, f.ExcludePaths} {
		for _, pattern := range group {
			if _, err := path.Match(pattern, ""); err != nil || pattern == "" {
				return errs.Newf(errs.InvalidArgument, "无效筛选规则 %q", pattern)
			}
		}
	}
	for _, rules := range [][]string{f.IncludePaths, f.ExcludePaths} {
		for _, pattern := range rules {
			if !validRelativePattern(pattern) {
				return errs.Newf(errs.InvalidArgument, "筛选路径须为相对路径：%q", pattern)
			}
		}
	}
	return nil
}

func validRelativePattern(pattern string) bool {
	hasDrive := len(pattern) > 1 && pattern[1] == ':' &&
		strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", rune(pattern[0]))
	return !hasDrive && !path.IsAbs(pattern) && path.Clean(pattern) == pattern && pattern != "." &&
		pattern != ".." && !strings.HasPrefix(pattern, "../") && !strings.ContainsRune(pattern, '\\')
}

func (f Filter) bounds() (from, to time.Time, err error) {
	if (f.MinBytes != nil && *f.MinBytes < 0) || (f.MaxBytes != nil && *f.MaxBytes < 0) ||
		(f.MinBytes != nil && f.MaxBytes != nil && *f.MinBytes > *f.MaxBytes) {
		return from, to, errs.Newf(errs.InvalidArgument, "文件大小范围无效：须为非负字节数且下限不大于上限")
	}
	if f.ModifiedFrom != "" {
		if from, err = time.Parse(time.RFC3339Nano, f.ModifiedFrom); err != nil {
			return from, to, errs.Newf(errs.InvalidArgument, "修改时间下限无效")
		}
	}
	if f.ModifiedTo != "" {
		if to, err = time.Parse(time.RFC3339Nano, f.ModifiedTo); err != nil {
			return from, to, errs.Newf(errs.InvalidArgument, "修改时间上限无效")
		}
	}
	if f.ModifiedFrom != "" && f.ModifiedTo != "" && from.After(to) {
		return from, to, errs.Newf(errs.InvalidArgument, "修改时间下限不能晚于上限")
	}
	return from, to, nil
}

func (f Filter) active() bool {
	return len(f.IncludeDirs)+len(f.ExcludeDirs)+len(f.IncludeFiles)+len(f.ExcludeFiles)+len(f.IncludePaths)+len(f.ExcludePaths) != 0 ||
		f.MinBytes != nil || f.MaxBytes != nil || f.ModifiedFrom != "" || f.ModifiedTo != ""
}

// ScanFiltered 按规则筛选节点，保留入选节点的祖先目录
func ScanFiltered(root string, f Filter) ([]Entry, []string, []Skip, error) {
	if !f.active() {
		entries, skips, err := Scan(root)
		return entries, nil, skips, err
	}
	if err := f.validatePatterns(); err != nil {
		return nil, nil, nil, err
	}
	from, to, err := f.bounds()
	if err != nil {
		return nil, nil, nil, err
	}
	if err := checkScanRoot(root); err != nil {
		return nil, nil, nil, err
	}
	var excluded []string
	entries, skips, err := scanFSWhere(os.DirFS(root), root, func(name string, d fs.DirEntry) bool {
		remove := f.excludeName(name, d.IsDir())
		if remove {
			excluded = append(excluded, name)
		}
		return remove
	})
	if err != nil {
		return nil, nil, nil, err
	}
	keep := make(map[string]bool)
	for _, entry := range entries {
		if f.keepEntry(entry, from, to) {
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

// Excluded 报告相对路径或它所在的任一目录是否命中排除规则：目录看路径和目录名，文件看路径和文件名。
// 实时监视用它跳过被排除的目录和事件；扫描时排除的目录整棵剪掉，不会走到这里
func (f Filter) Excluded(name string, isDir bool) bool {
	if f.excludedName(name, isDir) {
		return true
	}
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		if f.excludedName(parent, true) {
			return true
		}
	}
	return false
}

func (f Filter) excludedName(name string, isDir bool) bool {
	if fullMatches(f.ExcludePaths, name) {
		return true
	}
	if isDir {
		return matches(f.ExcludeDirs, name)
	}
	return matches(f.ExcludeFiles, path.Base(name))
}

func (f Filter) excludeName(name string, isDir bool) bool {
	if f.excludedName(name, isDir) {
		return true
	}
	if isDir {
		return false
	}
	return !f.inDirectory(path.Dir(name)) || !f.includedPath(name) ||
		(len(f.IncludeFiles) != 0 && !matches(f.IncludeFiles, path.Base(name)))
}

func (f Filter) keepEntry(entry Entry, from, to time.Time) bool {
	if entry.Kind == KindDir {
		return f.inDirectory(entry.Path) && f.includedPath(entry.Path)
	}
	return (f.MinBytes == nil || entry.Size >= *f.MinBytes) &&
		(f.MaxBytes == nil || entry.Size <= *f.MaxBytes) &&
		(f.ModifiedFrom == "" || !entry.ModTime.Before(from)) &&
		(f.ModifiedTo == "" || !entry.ModTime.After(to))
}

func (f Filter) includedPath(name string) bool {
	if len(f.IncludePaths) == 0 {
		return true
	}
	for ; name != "."; name = path.Dir(name) {
		if fullMatches(f.IncludePaths, name) {
			return true
		}
	}
	return false
}

func fullMatches(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if ok, _ := path.Match(pattern, name); ok {
			return true
		}
	}
	return false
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
