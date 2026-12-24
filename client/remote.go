package main

import (
	"errors"
	"slices"

	"client/internal/errs"
	"client/internal/tasks"
)

// RemoteReply 只向界面返回可选目标，令牌留在 Go 进程
type RemoteReply struct {
	Reply
	Targets []string `json:"targets"`
}

// LoginRemote 登录 HTTPS 服务并列举当前账号的仓库
func (a *App) LoginRemote(address, username, password, certificate string) RemoteReply {
	targets, err := a.remote.Login(a.ctx, address, username, password, certificate)
	return RemoteReply{Reply: reply(err), Targets: targets}
}

// ListRemoteRepositories 使用当前会话刷新远端仓库
func (a *App) ListRemoteRepositories() RemoteReply {
	targets, err := a.remote.List(a.ctx)
	return RemoteReply{Reply: reply(err), Targets: targets}
}

// ForgetRemote 切换账号时清除本机登录状态
func (a *App) ForgetRemote() {
	a.remote.Forget()
}

// OpenRemoteRepository 列出当前账号选定仓库中已发布的版本
func (a *App) OpenRemoteRepository(target string) RepositoryReply {
	store, err := a.remote.OpenRemote(target)
	if err != nil {
		return RepositoryReply{Reply: reply(err)}
	}
	versions, err := store.ListVersions(a.ctx)
	return RepositoryReply{Reply: reply(err), Path: target, Versions: versions}
}

func (a *App) checkRemoteTarget(task tasks.Task) error {
	if task.TargetKind != tasks.TargetRemote {
		return nil
	}
	targets, err := a.remote.List(a.ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(targets, task.Destination) {
		return errs.Wrap(errors.New("当前账号无权使用该仓库，请重新登录并选择仓库"), errs.RemoteLoginRequired)
	}
	return nil
}
