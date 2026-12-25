//go:build linux || darwin

package main

import (
	"os"
	"syscall"
)

// 锁覆盖清理和整个服务期，第二个进程无法趁两次上传请求之间回收数据
func lockStorage(dir string) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
