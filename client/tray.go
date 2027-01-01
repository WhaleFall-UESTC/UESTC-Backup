package main

import (
	_ "embed"
	"sync"

	"github.com/getlantern/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

var trayOnce sync.Once

func (a *App) startTray() {
	trayOnce.Do(func() {
		go systray.Run(func() {
			systray.SetIcon(trayIcon)
			systray.SetTitle("Packup")
			systray.SetTooltip("Packup")
			show := systray.AddMenuItem("打开窗口", "显示 Packup 窗口")
			systray.AddSeparator()
			exit := systray.AddMenuItem("退出", "停止调度并退出 Packup")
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
