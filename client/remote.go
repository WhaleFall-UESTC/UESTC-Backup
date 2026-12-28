package main

import (
	"errors"
	"slices"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/tasks"
)

// RemoteReply 只向界面返回资料与仓库，令牌留在 Go 进程
type RemoteReply struct {
	Reply
	Profile manager.Profile `json:"profile"`
	Targets []string        `json:"targets"`
}

func (a *App) RegisterRemote(username, email, phone, password string) Reply {
	p := manager.Profile{Username: username, Email: email, Phone: phone}
	return reply(manager.Register(a.ctx, a.remoteOrigin, a.remoteCert, p, password))
}

func (a *App) LoginRemote(username, password string) RemoteReply {
	targets, p, err := a.remote.Login(a.ctx, a.remoteOrigin, username, password, a.remoteCert)
	return RemoteReply{Reply: reply(err), Targets: targets, Profile: p}
}

func (a *App) ResumeRemote() RemoteReply {
	targets, p, err := a.remote.Resume(a.ctx)
	return RemoteReply{Reply: reply(err), Targets: targets, Profile: p}
}

func (a *App) UpdateProfile(p manager.Profile) RemoteReply {
	saved, err := a.remote.UpdateProfile(a.ctx, p)
	return RemoteReply{Reply: reply(err), Profile: saved}
}

// ListRemoteRepositories 使用当前会话刷新远端仓库
func (a *App) ListRemoteRepositories() RemoteReply {
	targets, err := a.remote.List(a.ctx)
	return RemoteReply{Reply: reply(err), Targets: targets}
}

func (a *App) LogoutRemote() Reply {
	return reply(a.remote.Logout(a.ctx))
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
