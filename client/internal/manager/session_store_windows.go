package manager

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	maxCredentialBlob       = 2560
)

var (
	advapi     = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi.NewProc("CredReadW")
	credWrite  = advapi.NewProc("CredWriteW")
	credDelete = advapi.NewProc("CredDeleteW")
	credFree   = advapi.NewProc("CredFree")
)

type windowsCredential struct {
	flags, kind             uint32
	target, comment         *uint16
	lastWritten             windows.Filetime
	size                    uint32
	blob                    *byte
	persist, attributeCount uint32
	attributes              unsafe.Pointer
	alias, username         *uint16
}

type windowsSessionStore struct{}

func systemSessionStore() sessionStore { return windowsSessionStore{} }

func credentialTarget(origin string) (*uint16, error) {
	return windows.UTF16PtrFromString("UESTC-Backup/session/" + origin)
}

func (windowsSessionStore) load(origin string) (string, error) {
	target, err := credentialTarget(origin)
	if err != nil {
		return "", err
	}
	var cred *windowsCredential
	//nolint:gosec // CredReadW 需要接收 CREDENTIALW 指针的地址
	ok, _, callErr := credRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if ok == 0 {
		if callErr == windows.ERROR_NOT_FOUND {
			return "", nil
		}
		return "", callErr
	}
	//nolint:gosec // CredFree 释放 CredReadW 分配的原始指针
	defer func() { _, _, _ = credFree.Call(uintptr(unsafe.Pointer(cred))) }()
	//nolint:gosec // 凭据缓冲区由 CredReadW 分配，在 CredFree 前复制
	return string(unsafe.Slice(cred.blob, cred.size)), nil
}

func (windowsSessionStore) save(origin, token string) error {
	target, err := credentialTarget(origin)
	if err != nil {
		return err
	}
	if len(token) > maxCredentialBlob {
		return errors.New("session token exceeds Windows credential size")
	}
	blob := []byte(token)
	cred := windowsCredential{
		kind: credTypeGeneric, target: target, size: uint32(len(blob)),
		//nolint:gosec // CredWriteW 使用该指针和 size 读取令牌字节
		blob: unsafe.SliceData(blob), persist: credPersistLocalMachine,
	}
	//nolint:gosec // CredWriteW 接收 CREDENTIALW 的地址
	ok, _, callErr := credWrite.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if ok == 0 {
		return callErr
	}
	return nil
}

func (windowsSessionStore) remove(origin string) error {
	target, err := credentialTarget(origin)
	if err != nil {
		return err
	}
	//nolint:gosec // CredDeleteW 接收以 NUL 结尾的 UTF-16 地址
	ok, _, callErr := credDelete.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	if ok == 0 && callErr != windows.ERROR_NOT_FOUND {
		return callErr
	}
	return nil
}
