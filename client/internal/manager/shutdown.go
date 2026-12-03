package manager

import "context"

// HasRunning 报告是否有活动作业
func HasRunning() bool {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	for _, j := range jobs {
		if j.state == StateRunning {
			return true
		}
	}
	return false
}

// CancelRunning 取消活动作业并等它退出
func CancelRunning(ctx context.Context) error {
	jobsMu.Lock()
	var running *job
	for _, j := range jobs {
		if j.state == StateRunning {
			running = j
			break
		}
	}
	if running == nil {
		jobsMu.Unlock()
		return nil
	}
	running.cancel()
	done := running.done
	jobsMu.Unlock()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
