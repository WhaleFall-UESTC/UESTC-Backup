//go:build unix

package repository

import (
	"errors"
	"os"

	"client/internal/errs"
	"golang.org/x/sys/unix"
)

func lockOperation(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return errs.Newf(errs.JobBusy, "仓库有操作正在进行")
	}
	return err
}
