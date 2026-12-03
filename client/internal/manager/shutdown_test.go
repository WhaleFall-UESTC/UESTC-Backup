package manager

import (
	"context"
	"sync"
	"testing"
	"time"

	"client/internal/backup"
)

// 没有活动作业时不需要取消，直接允许关窗
func TestCancelRunningWithoutJob(t *testing.T) {
	useTempConfig(t)
	if err := CancelRunning(context.Background()); err != nil {
		t.Fatalf("CancelRunning() error = %v", err)
	}
}

// 关窗前取消要等作业真正退出，不能刚发出取消就让进程结束
func TestCancelRunningWaitsForCleanup(t *testing.T) {
	useTempConfig(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	id, err := start(jobSpec{kind: KindVerify}, func(ctx context.Context, _ func(backup.Progress)) (*Result, error) {
		close(entered)
		<-ctx.Done()
		<-release
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatalf("start() error = %v", err)
	}
	<-entered

	if !HasRunning() {
		t.Fatal("HasRunning() = false, want true")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		err := CancelRunning(ctx)
		finished <- err
	}()

	select {
	case err := <-finished:
		t.Fatalf("CancelRunning() returned before cleanup: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("CancelRunning() error = %v", err)
	}
	if HasRunning() {
		t.Error("HasRunning() after cancel = true, want false")
	}
	if s, err := GetJob(id); err != nil || s.State != StateCancelled {
		t.Errorf("GetJob(%s) = %+v, %v, want cancelled", id, s, err)
	}
}

// 关窗等待不能卡在向前端推送结束事件上，Windows 上推送需要 UI 线程
func TestCancelRunningDoesNotWaitForSubscribers(t *testing.T) {
	useTempConfig(t)
	entered := make(chan struct{})
	id, err := start(jobSpec{kind: KindVerify}, func(ctx context.Context, _ func(backup.Progress)) (*Result, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatalf("start() error = %v", err)
	}
	<-entered

	publishing := make(chan struct{})
	subscriberDone := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	unsub := Subscribe(func(s Snapshot) {
		if s.State != StateCancelled {
			return
		}
		close(publishing)
		<-release
		close(subscriberDone)
	})
	defer func() {
		unblock()
		select {
		case <-publishing:
			<-subscriberDone
		default:
		}
		unsub()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		err := CancelRunning(ctx)
		finished <- err
	}()

	select {
	case <-publishing:
	case <-time.After(time.Second):
		t.Fatal("cancelled snapshot was not published")
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("CancelRunning() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("CancelRunning() waited for a subscriber")
	}
	if s, err := GetJob(id); err != nil || s.State != StateCancelled {
		t.Errorf("GetJob(%s) = %+v, %v, want cancelled", id, s, err)
	}
}
