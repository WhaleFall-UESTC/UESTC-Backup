package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"client/internal/manager"
)

const (
	keepRunningButton    = "继续运行"
	closeAndCancelButton = "取消作业并关闭"
)

// beforeClose 在作业运行时先确认，用户确认后等作业清理完再允许关窗
func (a *App) beforeClose(ctx context.Context) (keepOpen bool) {
	a.stopScheduler()
	defer func() {
		if keepOpen {
			a.startScheduler()
		}
	}()
	settings, settingsErr := manager.GetSettings()
	if manager.HasRunning() {
		answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
			Type:          runtime.QuestionDialog,
			Title:         "还有作业正在运行",
			Message:       "关闭窗口会取消当前作业。未完成的备份不会保留，已有归档不受影响。\n\n仍要关闭吗？",
			Buttons:       []string{keepRunningButton, closeAndCancelButton},
			DefaultButton: keepRunningButton,
			CancelButton:  keepRunningButton,
		})
		if err != nil || answer != closeAndCancelButton {
			a.trayExitRequested = false
			if settingsErr == nil && settings.MinimizeToTray {
				runtime.WindowHide(ctx)
			}
			return true
		}
		if err := manager.CancelRunning(ctx); err != nil {
			_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type:    runtime.ErrorDialog,
				Title:   "无法关闭",
				Message: "作业未能停止，窗口保持打开。\n" + err.Error(),
			})
			return true
		}
		return false
	}
	if a.trayExitRequested {
		return false
	}
	if settingsErr == nil && settings.MinimizeToTray {
		runtime.WindowHide(ctx)
		return true
	}
	return false
}
