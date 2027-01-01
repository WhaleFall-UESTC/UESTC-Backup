package manager

import (
	"crypto/sha256"
	"fmt"

	"client/internal/errs"
	"client/internal/tasks"
)

type scheduleCredentials interface {
	read(key string) (string, error)
	write(key, password string) error
	remove(key string) error
}

var newScheduleCredentials = func() scheduleCredentials { return nil }

func credentialKey(w Workspace, t tasks.Task) string {
	path, _ := w.TasksPath()
	sum := sha256.Sum256(fmt.Appendf(nil, "%q/%q/%q/%q", path, t.ID, t.TargetKind, t.Destination))
	return fmt.Sprintf("UESTC-Backup/schedule/%x", sum)
}

// automated 报告任务开了定时或实时，两者的口令授权共用一套
func automated(t tasks.Task) bool {
	return t.Schedule != nil || t.Realtime
}

// needsPassword 报告任务跑起来要不要口令：仓库和加密归档要，明文归档不要
func needsPassword(t tasks.Task) bool {
	return t.TargetKind != tasks.TargetArchive || t.Encrypted
}

func scheduledTask(list []tasks.Task, id string) (tasks.Task, error) {
	for _, t := range list {
		if t.ID == id && automated(t) {
			return t, nil
		}
	}
	return tasks.Task{}, errs.Newf(errs.InvalidArgument, "任务不存在或未启用定时或实时备份")
}

func (s *Scheduler) schedulePassword(t tasks.Task, session scheduleSession) (password string, saved bool) {
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.matchesSchedule(session) {
		return "", false
	}
	return s.passwordLocked(session.workspace, t)
}

func (s *Scheduler) passwordLocked(w Workspace, t tasks.Task) (password string, saved bool) {
	if !needsPassword(t) {
		return "", false
	}
	if s.credentials != nil {
		key := credentialKey(w, t)
		if s.rejected[key] {
			return "", true
		}
		if password, err := s.credentials.read(key); err == nil && password != "" {
			return password, true
		}
	}
	return s.remote.passwords[targetForSchedule(t)], false
}

// CredentialStatus 返回开了定时或实时的任务是否待解锁，以及是否存在可用的已保存口令；不需要口令的任务从不待解锁
func (s *Scheduler) CredentialStatus(w Workspace, t tasks.Task) (locked, saved bool) {
	if !automated(t) || !needsPassword(t) {
		return false, false
	}
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workspace != w {
		return true, false
	}
	password, saved := s.passwordLocked(w, t)
	return password == "", saved
}

// StartBackupWithCredential 在手动备份成功后保存用户授权的口令
func (s *Scheduler) StartBackupWithCredential(id, password string) (string, error) {
	if s.credentials == nil {
		return "", errs.Newf(errs.InvalidArgument, "当前系统不支持保存自动备份口令")
	}
	session := s.remote.scheduleSession()
	list, err := session.workspace.ListTasks()
	if err != nil {
		return "", err
	}
	t, err := scheduledTask(list, id)
	if err != nil {
		return "", err
	}
	return s.remote.startTaskBackup(t, password, s.manualRun(session, password, true))
}

func (s *Scheduler) rememberPassword(session scheduleSession, t tasks.Task, password string, save bool, result *Result) {
	if !needsPassword(t) {
		return
	}
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.matchesSchedule(session) {
		return
	}
	w := session.workspace
	list, err := w.ListTasks()
	if err != nil {
		return
	}
	current, err := scheduledTask(list, t.ID)
	if err != nil || targetForSchedule(current) != targetForSchedule(t) {
		return
	}
	target := targetForSchedule(t)
	if save {
		key := credentialKey(w, t)
		if err := s.credentials.write(key, password); err != nil {
			result.CredentialWarning = "无法将口令保存到 Windows 凭据管理器，请重试"
			return
		}
		delete(s.rejected, key)
		delete(r.passwords, target)
		return
	}
	if _, saved := s.passwordLocked(w, t); saved {
		return
	}
	if r.passwords == nil {
		r.passwords = make(map[scheduledTarget]string)
	}
	r.passwords[target] = password
}

// RevokeCredential 移除当前工作区保存的口令和会话内的解锁状态
func (s *Scheduler) RevokeCredential(id string) error {
	browseMu.Lock()
	defer browseMu.Unlock()
	if HasRunning() {
		return errs.Newf(errs.JobBusy, "请等当前作业结束后再撤销授权")
	}
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.workspace
	list, err := w.ListTasks()
	if err != nil {
		return err
	}
	t, err := scheduledTask(list, id)
	if err != nil {
		return err
	}
	return s.discardCredentialLocked(w, t)
}

// SaveTask 更新任务，并在停用计划或切换仓库时撤销旧授权
func (s *Scheduler) SaveTask(w Workspace, name string, t tasks.Task) error {
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workspace != w {
		return errs.New(errs.RemoteLoginRequired)
	}
	return w.saveTask(name, t, func(old tasks.Task) error { return s.discardCredentialLocked(w, old) })
}

// DeleteTask 移除当前工作区的任务及其定时备份授权
func (s *Scheduler) DeleteTask(name string, removeArchive bool) error {
	r := s.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.workspace
	return w.deleteTask(name, removeArchive, func(old tasks.Task) error { return s.discardCredentialLocked(w, old) })
}

func (s *Scheduler) discardCredentialLocked(w Workspace, t tasks.Task) error {
	if err := s.forgetPasswordLocked(w, t, true); err != nil {
		return errs.Newf(errs.IO, "无法删除 Windows 凭据管理器中的口令，请重试")
	}
	return nil
}

func (s *Scheduler) forgetPasswordLocked(w Workspace, t tasks.Task, saved bool) error {
	delete(s.remote.passwords, targetForSchedule(t))
	if saved && s.credentials != nil {
		key := credentialKey(w, t)
		if err := s.credentials.remove(key); err != nil {
			s.rejected[key] = true
			return err
		}
		delete(s.rejected, key)
	}
	return nil
}
