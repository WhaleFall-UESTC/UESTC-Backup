package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"client/internal/errs"
)

// Profile 的联系方式也用作登录标识，头像只接受预设表情或内嵌 JPEG。
type Profile struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Avatar   string `json:"avatar"`
}

// Register 不携带已有会话，初始头像由服务端分配。
func Register(ctx context.Context, address, certificate string, p Profile, password string) error {
	var s RemoteSession
	if err := s.connect(address, certificate); err != nil {
		return err
	}
	defer s.clear()
	body, err := json.Marshal(map[string]string{"username": p.Username, "email": p.Email, "phone": p.Phone, "password": password})
	if err != nil {
		return err
	}
	return s.request(ctx, http.MethodPost, "/auth/signup", bytes.NewReader(body), nil)
}

// UpdateProfile 返回服务端规范化后的资料，绑定冲突时保留原有会话。
func (s *RemoteSession) UpdateProfile(ctx context.Context, p Profile) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == "" {
		return Profile{}, errs.New(errs.RemoteLoginRequired)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return Profile{}, err
	}
	var saved Profile
	if err := s.request(ctx, http.MethodPut, "/auth/profile", bytes.NewReader(raw), &saved); err != nil {
		return Profile{}, err
	}
	s.profile = saved
	return saved, nil
}

// Logout 即使无法通知服务端也会清除本机凭据。
func (s *RemoteSession) Logout(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.clear()
	if s.token == "" && s.remembered != nil {
		saved := s.remembered
		token, err := saved.store.load(saved.origin)
		if err != nil {
			return errors.Join(s.forget(), errors.New("无法确认服务端会话已撤销"))
		}
		if token != "" {
			if err := s.connect(saved.origin, saved.certificate); err != nil {
				return errors.Join(s.forget(), err)
			}
			s.token = token
		}
	}
	forgetErr := s.forget()
	if s.token == "" {
		return forgetErr
	}
	err := s.request(ctx, http.MethodPost, "/auth/logout", nil, nil)
	if errors.Is(err, errs.New(errs.RemoteLoginRequired)) {
		err = nil
	}
	if err != nil {
		err = errors.Join(errors.New("无法确认服务端会话已撤销"), err)
	}
	return errors.Join(forgetErr, err)
}

func (s *RemoteSession) expire() error {
	err := s.forget()
	// 清空会话会丢掉仓库地址，先记下它，界面才能判断过期通知属于哪个账号
	owner := s.workspace.target
	s.clear()
	if s.OnExpired != nil && owner != "" {
		s.OnExpired(owner)
	}
	return err
}
