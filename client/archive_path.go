package main

import "client/internal/manager"

// ArchivePathReply 返回预览路径或编辑任务时回填的目录和文件名
type ArchivePathReply struct {
	Reply
	Path string `json:"path"`
	Dir  string `json:"dir"`
	File string `json:"file"`
}

// ArchivePath 预览单文件归档的保存位置
func (a *App) ArchivePath(source, dir, file string) ArchivePathReply {
	path, err := manager.ArchivePath(source, dir, file)
	return ArchivePathReply{Reply: reply(err), Path: path}
}

// SplitArchivePath 拆分已保存的归档路径
func (a *App) SplitArchivePath(path string) ArchivePathReply {
	dir, file, err := manager.SplitArchivePath(path)
	return ArchivePathReply{Reply: reply(err), Dir: dir, File: file}
}
