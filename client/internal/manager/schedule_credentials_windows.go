package manager

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	credMaxBlobSize         = 2560
)

// 与 Win32 CREDENTIALW 的字段顺序及对齐一致
type windowsCredential struct {
	flags, kind     uint32
	target, comment *uint16
	lastWritten     windows.Filetime
	blobSize        uint32
	blob            *byte
	persist         uint32
	attributeCount  uint32
	attributes      unsafe.Pointer
	alias, userName *uint16
}

var (
	advapi32   = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi32.NewProc("CredReadW")
	credWrite  = advapi32.NewProc("CredWriteW")
	credDelete = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

type windowsScheduleCredentials struct{}

func init() {
	newScheduleCredentials = func() scheduleCredentials { return windowsScheduleCredentials{} }
}

func (windowsScheduleCredentials) read(key string) (string, error) {
	target, err := windows.UTF16PtrFromString(key)
	if err != nil {
		return "", err
	}
	var credential *windowsCredential
	//nolint:gosec // CredReadW 接收目标字符串和 CREDENTIALW 输出指针
	ok, _, err := credRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&credential)))
	if ok == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", nil
		}
		return "", err
	}
	defer func() {
		//nolint:gosec // CredFree 释放 CredReadW 返回的 Win32 缓冲区
		_, _, _ = credFree.Call(uintptr(unsafe.Pointer(credential)))
	}()
	//nolint:gosec // 在 CredFree 前复制 Win32 分配的凭据内容
	blob := unsafe.Slice(credential.blob, credential.blobSize)
	defer clear(blob)
	return string(blob), nil
}

func (windowsScheduleCredentials) write(key, password string) error {
	if len(password) == 0 || len(password) > credMaxBlobSize {
		return windows.ERROR_INVALID_PARAMETER
	}
	target, err := windows.UTF16PtrFromString(key)
	if err != nil {
		return err
	}
	blob := []byte(password)
	defer clear(blob)
	credential := windowsCredential{
		kind: credTypeGeneric, target: target, blobSize: uint32(len(blob)), blob: &blob[0], persist: credPersistLocalMachine,
	}
	//nolint:gosec // CredWriteW 同步读取 CREDENTIALW 和凭据内容
	ok, _, err := credWrite.Call(uintptr(unsafe.Pointer(&credential)), 0)
	if ok == 0 {
		return err
	}
	return nil
}

func (windowsScheduleCredentials) remove(key string) error {
	target, err := windows.UTF16PtrFromString(key)
	if err != nil {
		return err
	}
	//nolint:gosec // CredDeleteW 同步读取目标字符串
	ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	if ok == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return err
	}
	return nil
}
