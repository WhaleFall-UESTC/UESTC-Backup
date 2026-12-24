package repository

import (
	"errors"
	"os"

	"client/internal/errs"
	"golang.org/x/sys/windows"
)

func lockOperation(f *os.File) error {
	var offset windows.Overlapped
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errs.Newf(errs.JobBusy, "仓库有操作正在进行")
	}
	return err
}
