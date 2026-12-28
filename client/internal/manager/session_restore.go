package manager

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"client/internal/errs"
)

type rememberedSession struct {
	store               sessionStore
	origin, certificate string
}

// RememberRemote 配置当前客户端允许恢复的服务地址
func (s *RemoteSession) RememberRemote(address, certificate string) {
	origin, err := remoteOrigin(address)
	store := systemSessionStore()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && store != nil {
		s.remembered = &rememberedSession{store: store, origin: origin, certificate: certificate}
	}
}

// Resume 恢复当前服务的会话，并读取账号资料和仓库
func (s *RemoteSession) Resume(ctx context.Context) ([]string, Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" {
		return slices.Clone(s.targets), s.profile, nil
	}
	saved := s.remembered
	if saved == nil {
		return nil, Profile{}, nil
	}
	token, err := saved.store.load(saved.origin)
	if err != nil {
		return nil, Profile{}, errs.Newf(errs.IO, "无法读取本机登录凭据")
	}
	if token == "" {
		return nil, Profile{}, nil
	}
	if err := s.connect(saved.origin, saved.certificate); err != nil {
		return nil, Profile{}, err
	}
	s.token = token

	var profile Profile
	if err := s.request(ctx, http.MethodGet, "/auth/profile", nil, &profile); err != nil {
		s.clear()
		return nil, Profile{}, err
	}
	targets, err := s.list(ctx)
	if err != nil {
		s.clear()
		return nil, Profile{}, err
	}
	if err := s.bindAccount(profile, targets); err != nil {
		s.clear()
		return nil, Profile{}, err
	}
	return targets, profile, nil
}

func (s *RemoteSession) bindAccount(profile Profile, targets []string) error {
	if len(targets) == 0 {
		return errors.New("账号没有可用的私有仓库")
	}
	workspace := Workspace{target: targets[0]}
	if err := workspace.importLegacy(targets); err != nil {
		return err
	}
	s.workspace = workspace
	s.profile = profile
	return nil
}

func (s *RemoteSession) forget() error {
	if saved := s.remembered; saved != nil {
		if err := saved.store.remove(saved.origin); err != nil {
			return errs.Wrap(errors.New("无法删除本机登录凭据"), errs.IO)
		}
	}
	return nil
}
