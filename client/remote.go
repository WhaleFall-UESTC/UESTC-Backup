package main

import "client/internal/manager"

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
	// 整个客户端共用 a.remote。服务地址由应用提供，用户只需在登录框输入账号和密码
	targets, p, err := a.remote.Login(a.ctx, a.remoteOrigin, username, password, a.remoteCert)
	return RemoteReply{Reply: reply(err), Targets: targets, Profile: p}
}

func (a *App) GetAccount() RemoteReply {
	targets, profile, err := a.remote.Resume(a.ctx)
	return RemoteReply{Reply: reply(err), Profile: profile, Targets: targets}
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
	// 列版本只需登录授权。等用户选中一版、要查看里面的文件时，才需要仓库口令
	versions, err := store.ListVersions(a.ctx)
	return RepositoryReply{Reply: reply(err), Path: target, Versions: versions}
}

// GuestTaskCount 返回登录后可合并的游客任务数量
func (a *App) GuestTaskCount() (int, error) {
	return manager.GuestTaskCount()
}

// MergeGuestTasks 将游客任务合并到当前账号
func (a *App) MergeGuestTasks(target string) Reply {
	_, err := a.remote.MergeGuestTasks(target)
	return reply(err)
}
