package manager

import (
	"context"
	"errors"
	"reflect"
	"time"

	"client/internal/errs"
	"client/internal/tasks"
)

// Scheduler 在应用会话内运行当前工作区的增量计划
type Scheduler struct {
	remote *RemoteSession
	now    func() time.Time

	// 与会话内存口令共用 remote.mu
	credentials scheduleCredentials
	rejected    map[string]bool
}

type scheduledTarget struct {
	id          string
	destination string
	kind        tasks.TargetKind
}

func targetForSchedule(t tasks.Task) scheduledTarget {
	return scheduledTarget{t.ID, t.Destination, t.TargetKind}
}

// 登录代数区分同一账号的不同会话
type scheduleSession struct {
	workspace  Workspace
	generation uint64
}

func (s *RemoteSession) scheduleSession() scheduleSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scheduleSession{s.workspace, s.generation}
}

func (s *RemoteSession) matchesSchedule(session scheduleSession) bool {
	return s.generation == session.generation && s.workspace == session.workspace
}

// NewScheduler 为已授权的计划接入系统凭据管理器
func NewScheduler(remote *RemoteSession) *Scheduler {
	return &Scheduler{remote: remote, now: time.Now, credentials: newScheduleCredentials(), rejected: make(map[string]bool)}
}

// Locked 报告启用计划的任务是否仍需仓库口令
func (s *Scheduler) Locked(t tasks.Task) bool {
	locked, _ := s.CredentialStatus(s.remote.Workspace(), t)
	return locked
}

// StartBackup 手动执行任务，成功后解锁该任务在本次会话内的定时备份
func (s *Scheduler) StartBackup(name, password string) (string, error) {
	session := s.remote.scheduleSession()
	return s.remote.startBackupByName(name, password, s.manualRun(session, password, false))
}

func (s *Scheduler) manualRun(session scheduleSession, password string, save bool) backupRun {
	return backupRun{
		workspace: session.workspace,
		claim: func() error {
			if s.remote.scheduleSession() != session {
				return errs.ErrJobBusy
			}
			return nil
		},
		onResult: func(t tasks.Task, err error, result *Result) {
			if t.Schedule != nil && err == nil {
				s.rememberPassword(session, t, password, save, result)
			}
		},
	}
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
		if now.Before(due) {
			continue
		}
		password, saved := s.schedulePassword(t, session)
		if password == "" {
			continue
		}
		_, err := s.remote.startTaskBackup(t, password, backupRun{
			workspace: session.workspace,
			scheduled: true,
			claim: func() error {
				r := s.remote
				r.mu.Lock()
				defer r.mu.Unlock()
				if !r.matchesSchedule(session) {
					return errs.ErrJobBusy
				}
				if current, persisted := s.passwordLocked(session.workspace, t); current != password || persisted != saved {
					return errs.ErrJobBusy
				}
				return session.workspace.claimSchedule(t, now, due)
			},
			onResult: func(t tasks.Task, err error, _ *Result) {
				if !errors.Is(err, errs.ErrWrongPassword) {
					return
				}
				r := s.remote
				r.mu.Lock()
				defer r.mu.Unlock()
				if r.matchesSchedule(session) {
					_ = s.forgetPasswordLocked(session.workspace, t, saved)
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

// 打开远端仓库时不能持有任务锁。领用计划前重新核对，避免覆盖期间的编辑或删除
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
