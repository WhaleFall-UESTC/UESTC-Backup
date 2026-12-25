package main

import (
	"client/internal/backup"
	"client/internal/manager"
)

// FilterPreviewReply 返回筛选预览和扫描状态
type FilterPreviewReply struct {
	Reply
	manager.FilterPreview
}

// PreviewBackup 预览尚未保存的筛选规则
func (a *App) PreviewBackup(source string, filter backup.Filter) FilterPreviewReply {
	p, err := manager.PreviewBackup(source, filter)
	return FilterPreviewReply{Reply: reply(err), FilterPreview: p}
}
