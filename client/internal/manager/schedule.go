package manager

import (
	"context"
	"errors"
	"sync"
	"time"

	"client/internal/errs"
	"client/internal/tasks"
)

// Scheduler 在应用会话内运行增量计划并保留已验证的仓库口令
type Scheduler struct {
	remote *RemoteSession
	now    func() time.Time

	mu        sync.Mutex
	passwords map[scheduledTarget]string
}

type scheduledTarget struct {
	id          string
	destination string
	kind        tasks.TargetKind
}

func targetForSchedule(t tasks.Task) scheduledTarget {
	return scheduledTarget{t.ID, t.Destination, t.TargetKind}
}

// NewScheduler 创建一个尚未解锁任何仓库的调度器
func NewScheduler(remote *RemoteSession) *Scheduler {
	return &Scheduler{remote: remote, now: time.Now, passwords: make(map[scheduledTarget]string)}
}

// Locked 报告启用计划的任务是否仍需仓库口令
func (s *Scheduler) Locked(t tasks.Task) bool {
	return t.Schedule != nil && s.password(t) == ""
}

func (s *Scheduler) password(t tasks.Task) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.passwords[targetForSchedule(t)]
}

// StartBackup 手动执行任务，成功后解锁该任务在本次会话内的定时备份
func (s *Scheduler) StartBackup(name, password string) (string, error) {
	return s.remote.startBackupByName(name, password, backupRun{
		onResult: func(t tasks.Task, err error) {
			if t.Schedule == nil || err != nil {
				return
			}
			s.mu.Lock()
			s.passwords[targetForSchedule(t)] = password
			s.mu.Unlock()
		},
	})
}

// Run 在退出前检查到期计划，配置错误在变化时报告一次
func (s *Scheduler) Run(ctx context.Context, report func(error)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var lastError string
	for ctx.Err() == nil {
		if err := s.tick(); err == nil {
			lastError = ""
		} else if err.Error() != lastError {
			lastError = err.Error()
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) tick() error {
	if HasRunning() {
		return nil
	}
	tasksMu.Lock()
	defer tasksMu.Unlock()

	path, err := TasksPath()
	if err != nil {
		return err
	}
	list, err := tasks.Load(path)
	if err != nil {
		return err
	}
	now := s.now()
	for i, t := range list {
		if t.Schedule == nil || t.TargetKind == tasks.TargetArchive {
			continue
		}
		due := time.UnixMilli(t.Schedule.NextRun)
		password := s.password(t)
		if now.Before(due) || password == "" {
			continue
		}
		_, err := s.remote.startTaskBackup(t, password, backupRun{
			scheduled: true,
			claim: func() error {
				// 下次触发沿用原周期，错过的所有周期只领一次
				period := t.Schedule.Period()
				next := now.Add(period - now.Sub(due)%period)
				list[i].Schedule = &tasks.Schedule{Interval: t.Schedule.Interval, NextRun: next.UnixMilli()}
				return saveTasks(path, list)
			},
			onResult: func(t tasks.Task, err error) {
				if !errors.Is(err, errs.ErrWrongPassword) {
					return
				}
				s.mu.Lock()
				delete(s.passwords, targetForSchedule(t))
				s.mu.Unlock()
			},
		})
		if errors.Is(err, errs.ErrJobBusy) {
			return nil
		}
		return err
	}
	return nil
}
