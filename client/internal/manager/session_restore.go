package manager

import (
	"context"
	"errors"
	"net/http"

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
	return s.resume(ctx)
}

func (s *RemoteSession) resume(ctx context.Context) ([]string, Profile, error) {
	saved := s.remembered
	if s.token == "" {
		if saved == nil {
			return nil, Profile{}, errs.New(errs.RemoteLoginRequired)
		}
		token, err := saved.store.load(saved.origin)
		if err != nil {
			return nil, Profile{}, errs.Wrap(errors.New("无法读取本机登录凭据"), errs.IO)
		}
		if token == "" {
			return nil, Profile{}, errs.New(errs.RemoteLoginRequired)
		}
		if err := s.connect(saved.origin, saved.certificate); err != nil {
			return nil, Profile{}, err
		}
		s.token = token
	}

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
	return targets, profile, nil
}

func (s *RemoteSession) forget() error {
	if saved := s.remembered; saved != nil {
		if err := saved.store.remove(saved.origin); err != nil {
			return errs.Wrap(errors.New("无法删除本机登录凭据"), errs.IO)
		}
	}
	return nil
}
