package manager

import (
	"context"
	"fmt"

	"client/internal/backup"
	"client/internal/errs"
)

// start 登记作业并异步运行，返回作业号；同一时间只跑一个，避免 Windows 覆盖正在读取的归档
func start(spec jobSpec, exec func(ctx context.Context, emit func(backup.Progress)) (*Result, error)) (string, error) {
	browseMu.Lock()
	defer browseMu.Unlock()

	jobsMu.Lock()
	defer jobsMu.Unlock()
	for _, other := range jobs {
		if other.state == StateRunning {
			return "", errs.New(errs.JobBusy)
		}
	}
	if spec.claim != nil {
		if err := spec.claim(); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	nextJobID++
	j := &job{
		workspace: spec.workspace,
		id:        fmt.Sprintf("job-%d", nextJobID),
		kind:      spec.kind,
		trigger:   spec.trigger,
		taskID:    spec.taskID,
		task:      spec.task,
		archive:   spec.archive,
		state:     StateRunning,
		cancel:    cancel,
		done:      make(chan struct{}),
	}
	jobs[j.id] = j
	go runJob(ctx, j, exec)
	return j.id, nil
}
