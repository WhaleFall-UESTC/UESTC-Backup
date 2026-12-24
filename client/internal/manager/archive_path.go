package manager

import (
	"path/filepath"
	"strings"

	"client/internal/backup"
	"client/internal/errs"
)

// ArchivePath 让编辑器的预览和保存共用本机路径
func ArchivePath(source, dir, file string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errs.Newf(errs.InvalidArgument, "请选择保存目录或填写绝对路径")
	}
	if file == "" {
		if source == "" {
			return "", errs.Newf(errs.InvalidArgument, "请先选择源目录或填写文件名")
		}
		base := filepath.Base(filepath.Clean(source))
		if base == string(filepath.Separator) {
			base = "backup"
		}
		file = base + ".dbkp"
	}
	if file == "." || !filepath.IsLocal(file) || strings.ContainsAny(file, "/\\\x00") {
		return "", errs.Newf(errs.InvalidArgument, "文件名不能包含路径，请把目录填在文件夹一栏")
	}
	path := filepath.Join(dir, file)
	if source != "" {
		if err := backup.CheckDestination(path, source); err != nil {
			return "", errs.Newf(errs.InvalidArgument, "备份目标在源目录里面，换一个位置")
		}
	}
	return path, nil
}

// SplitArchivePath 保留盘符根目录和共享目录，避免编辑后变成相对路径
func SplitArchivePath(path string) (dir, file string, err error) {
	if !filepath.IsAbs(path) {
		return "", "", errs.Newf(errs.InvalidArgument, "请重新选择归档保存目录，目标必须是绝对路径")
	}
	dir, file = filepath.Split(path)
	// 旧编辑器在 Unix 上把绝对路径变成了工作目录下以反斜杠开头的文件名
	if filepath.Separator == '/' && strings.HasPrefix(file, `\`) {
		return "", file[strings.LastIndex(file, `\`)+1:], errs.Newf(errs.InvalidArgument, "归档路径异常，请编辑任务并重新选择保存目录")
	}
	return filepath.Clean(dir), file, nil
}
