package main

import (
	"sync"

	"github.com/getlantern/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var trayOnce sync.Once

func (a *App) startTray() {
	trayOnce.Do(func() {
		go systray.Run(func() {
			systray.SetTitle("UESTC-Backup")
			systray.SetTooltip("UESTC-Backup")
			show := systray.AddMenuItem("打开窗口", "显示 UESTC-Backup 窗口")
			systray.AddSeparator()
			exit := systray.AddMenuItem("退出", "停止调度并退出 UESTC-Backup")
			go func() {
				for {
					select {
					case <-show.ClickedCh:
						runtime.WindowShow(a.ctx)
					case <-exit.ClickedCh:
						a.trayExitRequested = true
						runtime.Quit(a.ctx)
						return
					}
				}
			}()
		}, func() {})
	})
}

func stopTray() { systray.Quit() }
