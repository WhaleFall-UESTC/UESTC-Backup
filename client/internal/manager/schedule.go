package manager

import (
	"context"
	"errors"
	"reflect"
	"time"

	"client/internal/errs"
	"client/internal/tasks"
)

// Scheduler 在应用会话内运行增量计划并保留已验证的仓库口令
type Scheduler struct {
	remote *RemoteSession
	now    func() time.Time
}

type scheduledTarget struct {
	id          string
	destination string
	kind        tasks.TargetKind
}

func targetForSchedule(t tasks.Task) scheduledTarget {
	return scheduledTarget{t.ID, t.Destination, t.TargetKind}
}

// 即使重新登录同一账号，也不能沿用上一次登录的口令。
type scheduleSession struct {
	workspace  Workspace
	generation uint64
}

func (s *RemoteSession) scheduleSession() scheduleSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scheduleSession{s.workspace, s.generation}
}

// NewScheduler 使用当前登录会话的仓库口令。
func NewScheduler(remote *RemoteSession) *Scheduler {
	return &Scheduler{remote: remote, now: time.Now}
}

// Locked 报告启用计划的任务是否仍需仓库口令
func (s *Scheduler) Locked(t tasks.Task) bool {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	return t.Schedule != nil && s.remote.passwords[targetForSchedule(t)] == ""
}

func (s *RemoteSession) password(t tasks.Task, session scheduleSession) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != session.generation || s.workspace != session.workspace {
		return ""
	}
	return s.passwords[targetForSchedule(t)]
}

// StartBackup 手动执行任务，成功后解锁该任务在本次会话内的定时备份
func (s *Scheduler) StartBackup(name, password string) (string, error) {
	session := s.remote.scheduleSession()
	return s.remote.startBackupByName(name, password, backupRun{
		workspace: session.workspace,
		onResult: func(t tasks.Task, err error) {
			if t.Schedule == nil || err != nil {
				return
			}
			r := s.remote
			r.mu.Lock()
			defer r.mu.Unlock()
			if session.generation != r.generation {
				return
			}
			if r.passwords == nil {
				r.passwords = make(map[scheduledTarget]string)
			}
			r.passwords[targetForSchedule(t)] = password
		},
	})
}

// Run 在退出前检查到期计划，配置错误在变化时报告一次
func (s *Scheduler) Run(ctx context.Context, report func(Workspace, error)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var lastError string
	for ctx.Err() == nil {
		session := s.remote.scheduleSession()
		if err := s.runDue(session); err == nil {
			lastError = ""
		} else if err.Error() != lastError {
			lastError = err.Error()
			report(session.workspace, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) runDue(session scheduleSession) error {
	if HasRunning() {
		return nil
	}
	list, err := session.workspace.ListTasks()
	if err != nil {
		return err
	}
	now := s.now()
	for _, t := range list {
		if t.Schedule == nil || t.TargetKind == tasks.TargetArchive {
			continue
		}
		due := time.UnixMilli(t.Schedule.NextRun)
		password := s.remote.password(t, session)
		if now.Before(due) || password == "" {
			continue
		}
		_, err := s.remote.startTaskBackup(t, password, backupRun{
			workspace: session.workspace,
			scheduled: true,
			claim: func() error {
				if s.remote.password(t, session) == "" {
					return errs.ErrJobBusy
				}
				return session.workspace.claimSchedule(t, now, due)
			},
			onResult: func(t tasks.Task, err error) {
				if !errors.Is(err, errs.ErrWrongPassword) {
					return
				}
				r := s.remote
				r.mu.Lock()
				defer r.mu.Unlock()
				if session.generation == r.generation {
					delete(r.passwords, targetForSchedule(t))
				}
			},
		})
		if errors.Is(err, errs.ErrJobBusy) {
			return nil
		}
		return err
	}
	return nil
}

// 打开远端仓库时不能持有任务锁。领用计划前重新核对，避免覆盖期间的编辑或删除。
func (w Workspace) claimSchedule(t tasks.Task, now, due time.Time) error {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	path, err := w.TasksPath()
	if err != nil {
		return err
	}
	list, err := tasks.Load(path)
	if err != nil {
		return err
	}
	i := tasks.Find(list, t.Name)
	if i < 0 || !reflect.DeepEqual(list[i], t) {
		return errs.ErrJobBusy
	}
	period := t.Schedule.Period()
	next := now.Add(period - now.Sub(due)%period)
	list[i].Schedule.NextRun = next.UnixMilli()
	return saveTasks(path, list)
}
