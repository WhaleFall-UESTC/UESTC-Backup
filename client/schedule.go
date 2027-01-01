package main

import (
	"context"
	goruntime "runtime"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/tasks"
)

func (a *App) startScheduler() {
	ctx, cancel := context.WithCancel(a.ctx)
	done := make(chan struct{})
	a.stopSchedule = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		a.scheduler.Run(ctx, func(w manager.Workspace, err error) {
			runtime.EventsEmit(a.ctx, "schedule:error", err.Error(), w.Target())
		})
	}()
}

func (a *App) stopScheduler() {
	if a.stopSchedule != nil {
		a.stopSchedule()
		a.stopSchedule = nil
	}
}

// TasksReply 是任务列表的返回值。LockedSchedules 和 SavedSchedules 按任务 ID 列出待解锁和已保存口令的任务，开了实时没开定时的也算在里面
type TasksReply struct {
	Reply
	Tasks                     []tasks.Task `json:"tasks"`
	LockedSchedules           []string     `json:"locked_schedules"`
	SavedSchedules            []string     `json:"saved_schedules"`
	CanSaveScheduleCredential bool         `json:"can_save_schedule_credential"`
}

// ListTasks 读出当前账号或游客的任务；还没有任务文件时是空列表，不让 null 到前端
func (a *App) ListTasks() TasksReply {
	w := a.remote.Workspace()
	list, err := w.ListTasks()
	if err != nil {
		return TasksReply{Reply: reply(err)}
	}
	if list == nil {
		list = []tasks.Task{}
	}
	result := TasksReply{Tasks: list, LockedSchedules: []string{}, SavedSchedules: []string{},
		CanSaveScheduleCredential: goruntime.GOOS == "windows"}
	if a.scheduler == nil {
		return result
	}
	for _, task := range list {
		locked, saved := a.scheduler.CredentialStatus(w, task)
		if locked {
			result.LockedSchedules = append(result.LockedSchedules, task.ID)
		}
		if saved {
			result.SavedSchedules = append(result.SavedSchedules, task.ID)
		}
	}
	return result
}

// StartBackupWithScheduleCredential 在手动备份成功后保存口令，供定时和实时备份使用
func (a *App) StartBackupWithScheduleCredential(id, password string) JobReply {
	if a.scheduler == nil {
		return startJob("", errs.ErrInvalidArgument)
	}
	return startJob(a.scheduler.StartBackupWithCredential(id, password))
}

// RevokeScheduleCredential 撤销定时和实时备份的授权
func (a *App) RevokeScheduleCredential(id string) Reply {
	if a.scheduler == nil {
		return reply(errs.ErrInvalidArgument)
	}
	return reply(a.scheduler.RevokeCredential(id))
}
