package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"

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

// TasksReply 是任务列表的返回值
type TasksReply struct {
	Reply
	Tasks           []tasks.Task `json:"tasks"`
	LockedSchedules []string     `json:"locked_schedules"`
}

// ListTasks 读出当前账号或游客的任务；还没有任务文件时是空列表，不让 null 到前端
func (a *App) ListTasks() TasksReply {
	list, err := a.remote.Workspace().ListTasks()
	if err != nil {
		return TasksReply{Reply: reply(err)}
	}
	if list == nil {
		list = []tasks.Task{}
	}
	locked := []string{}
	for _, task := range list {
		if a.scheduler != nil && a.scheduler.Locked(task) {
			locked = append(locked, task.ID)
		}
	}
	return TasksReply{Tasks: list, LockedSchedules: locked}
}
