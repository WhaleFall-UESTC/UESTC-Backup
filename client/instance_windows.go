//go:build windows

package main

import (
	"golang.org/x/sys/windows"
)

var instanceMutex windows.Handle

func ensureSingleInstance() bool {
	name, err := windows.UTF16PtrFromString("Local\\UESTC-Backup-single-instance")
	if err != nil {
		return false
	}
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		return false
	}
	if windows.GetLastError() == windows.ERROR_ALREADY_EXISTS {
		_ = windows.CloseHandle(h)
		return false
	}
	instanceMutex = h
	return true
}
