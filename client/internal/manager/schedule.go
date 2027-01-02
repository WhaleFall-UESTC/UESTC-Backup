package manager

import (
	"context"
	"errors"
	"reflect"
	"time"

	"client/internal/errs"
	"client/internal/tasks"
)

// Scheduler 在应用会话内运行当前工作区的定时计划和实时监视
type Scheduler struct {
	remote *RemoteSession
	now    func() time.Time

	// 与会话内存口令共用 remote.mu
	credentials scheduleCredentials
	rejected    map[string]bool

	// 实时监视只由调度循环读写：source 在 Run 里建立和关闭，事件也在循环里收集
	source  watchSource
	watches map[string]*realtimeWatch
	pending map[string]realtimeChange
	refs    map[string]int
}

type scheduledTarget struct {
	id          string
	destination string
	kind        tasks.TargetKind
	encrypted   bool
}

func targetForSchedule(t tasks.Task) scheduledTarget {
	return scheduledTarget{t.ID, t.Destination, t.TargetKind, needsPassword(t)}
}

// 登录代数区分同一账号的不同会话
// 同一账号重新登录后，workspace 仍指向原任务目录，但 generation 已改变，旧的调度请求不再有效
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
	return &Scheduler{remote: remote, now: time.Now, credentials: newScheduleCredentials(), rejected: make(map[string]bool),
		watches: map[string]*realtimeWatch{}, pending: map[string]realtimeChange{}, refs: map[string]int{}}
}

// Locked 报告开了定时或实时的任务是否仍需仓库口令
func (s *Scheduler) Locked(t tasks.Task) bool {
	locked, _ := s.CredentialStatus(s.remote.Workspace(), t)
	return locked
}

// StartBackup 手动执行任务，成功后解锁该任务在本次会话内的定时和实时备份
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
			if automated(t) && err == nil {
				s.rememberPassword(session, t, password, save, result)
			}
		},
	}
}

// Run 在退出前每秒检查到期计划和实时变化，配置错误在变化时报告一次。监视器随循环建立和关闭
func (s *Scheduler) Run(ctx context.Context, report func(Workspace, error)) {
	source, err := newWatchSource()
	if err != nil {
		report(s.remote.Workspace(), errs.Wrap(err, errs.IO))
	} else {
		s.source = source
		defer func() {
			s.source = nil
			s.resetWatches()
			_ = source.Close()
		}()
	}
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

// runDue 先核对监视并收集事件，再启动到期的定时备份，最后才是实时备份；闸门一次只放一个作业，定时优先
func (s *Scheduler) runDue(session scheduleSession) error {
	list, err := session.workspace.ListTasks()
	if err != nil {
		return err
	}
	now := s.now()
	watchErr := errors.Join(s.syncWatches(list, now), s.collectEvents(now))
	if HasRunning() {
		return watchErr
	}
	for _, t := range list {
		if t.Schedule == nil {
			continue
		}
		due := time.UnixMilli(t.Schedule.NextRun)
		if now.Before(due) {
			continue
		}
		password, saved := s.schedulePassword(t, session)
		if needsPassword(t) && password == "" {
			continue
		}
		_, err := s.remote.startTaskBackup(t, password, backupRun{
			workspace: session.workspace,
			trigger:   "scheduled",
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
			onResult: s.wrongPassword(session, saved),
		})
		if errors.Is(err, errs.ErrJobBusy) {
			return watchErr
		}
		return errors.Join(watchErr, err)
	}
	return errors.Join(watchErr, s.fireRealtime(session, list, now))
}

// wrongPassword 在仓库拒绝口令后丢掉这次用的已保存口令，任务回到待解锁
func (s *Scheduler) wrongPassword(session scheduleSession, saved bool) func(tasks.Task, error, *Result) {
	return func(t tasks.Task, err error, _ *Result) {
		if !errors.Is(err, errs.ErrWrongPassword) {
			return
		}
		r := s.remote
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.matchesSchedule(session) {
			_ = s.forgetPasswordLocked(session.workspace, t, saved)
		}
	}
}

// claimSchedule 领用到期的计划：写回下一次触发时间，不改变节奏
func (w Workspace) claimSchedule(t tasks.Task, now, due time.Time) error {
	period := t.Schedule.Period()
	return w.claimTask(t, func(current *tasks.Task) {
		current.Schedule.NextRun = now.Add(period - now.Sub(due)%period).UnixMilli()
	})
}

// claimRealtime 只核对任务没变，不动定时的 NextRun
func (w Workspace) claimRealtime(t tasks.Task) error {
	return w.claimTask(t, nil)
}

// 领用前重新读任务文件，任务被删或改过就放弃这次启动；alter 不为 nil 时改完写回。打开远端仓库时不能持有任务锁
func (w Workspace) claimTask(t tasks.Task, alter func(*tasks.Task)) error {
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
	if alter == nil {
		return nil
	}
	alter(&list[i])
	return saveTasks(path, list)
}
