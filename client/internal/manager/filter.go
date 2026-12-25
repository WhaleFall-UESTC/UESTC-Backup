package manager

import "client/internal/backup"

// FilterPreview 是只读扫描的入选路径和普通文件统计
type FilterPreview struct {
	Paths    []string   `json:"paths"`
	Files    int        `json:"files"`
	Bytes    int64      `json:"bytes"`
	Excluded []string   `json:"excluded"`
	Skips    []SkipInfo `json:"skips"`
}

// PreviewBackup 扫描源目录，不写归档或任务文件
func PreviewBackup(source string, filter backup.Filter) (FilterPreview, error) {
	entries, excluded, skips, err := backup.ScanFiltered(source, filter)
	if err != nil {
		return FilterPreview{}, err
	}
	p := FilterPreview{Paths: make([]string, 0, len(entries)), Excluded: excluded, Skips: skipInfos(skips)}
	for _, entry := range entries {
		p.Paths = append(p.Paths, entry.Path)
		if entry.Kind == backup.KindFile {
			p.Files++
			p.Bytes += entry.Size
		}
	}
	return p, nil
}
