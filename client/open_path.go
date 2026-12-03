package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"client/internal/errs"
)

// OpenPath 用系统文件管理器打开目录；文件则定位到所在目录
func (a *App) OpenPath(path string) Reply {
	if path == "" {
		return reply(errs.New(errs.InvalidArgument))
	}
	info, err := os.Stat(path)
	if err != nil {
		return reply(err)
	}
	cmd := revealCommand(runtime.GOOS, path, info.IsDir())
	if err := cmd.Start(); err != nil {
		return reply(err)
	}
	go func() { _ = cmd.Wait() }()
	return Reply{}
}

//nolint:gosec // 可执行文件固定，路径作为独立参数传递，不经过 shell
func revealCommand(goos, path string, directory bool) *exec.Cmd {
	switch goos {
	case "windows":
		if directory {
			return exec.Command("explorer", path)
		}
		return exec.Command("explorer", "/select,", path)
	case "darwin":
		if directory {
			return exec.Command("open", path)
		}
		return exec.Command("open", "-R", path)
	default:
		if !directory {
			path = filepath.Dir(path)
		}
		return exec.Command("xdg-open", path)
	}
}
