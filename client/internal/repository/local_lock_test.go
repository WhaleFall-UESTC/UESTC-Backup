package repository

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"

	"client/internal/errs"
)

func TestOperationLockAcrossProcesses(t *testing.T) {
	const key = "UESTC_TEST_LOCK_REPOSITORY"
	ctx := context.Background()
	if path := os.Getenv(key); path != "" {
		local, err := OpenLocal(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = local.LockOperation(ctx)
		if os.Getenv("UESTC_TEST_LOCK_BUSY") == "1" {
			if !errors.Is(err, errs.ErrJobBusy) {
				t.Fatalf("LockOperation = %v, want JobBusy", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		// 退出进程时仍持有锁，验证系统会释放它
		os.Exit(0)
		return
	}
	local, err := InitLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := func(busy string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOperationLockAcrossProcesses$")
		cmd.Env = append(os.Environ(), key+"="+local.Path(), "UESTC_TEST_LOCK_BUSY="+busy)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("lock subprocess = %v: %s", err, out)
		}
	}
	lock, err := local.LockOperation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	run("1")
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	run("0")
	lock, err = local.LockOperation(ctx)
	if err != nil {
		t.Fatalf("LockOperation(after subprocess exit) = %v", err)
	}
}
