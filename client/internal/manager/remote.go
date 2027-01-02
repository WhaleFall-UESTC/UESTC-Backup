package manager

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"client/internal/errs"
	"client/internal/repository"
)

// RemoteSession 将令牌限定在一次登录的服务地址，切换账号和刷新仓库串行执行
type RemoteSession struct {
	mu         sync.Mutex
	client     *http.Client
	server     string
	token      string
	targets    []string
	remembered *rememberedSession
	workspace  Workspace
	generation uint64
	passwords  map[scheduledTarget]string
	profile    Profile
	OnExpired  func(string)
}

var remoteID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func remoteOrigin(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errs.Wrap(errors.New("请填写 HTTPS 服务地址，仅包含主机名或 IP 和端口"), errs.InvalidArgument)
	}
	return "https://" + u.Host, nil
}

// Login 先清掉旧会话，登录失败也不能回退到上一个账号
func (s *RemoteSession) Login(ctx context.Context, address, username, password, certificate string) ([]string, Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
	if err := s.forget(); err != nil {
		return nil, Profile{}, err
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return nil, Profile{}, errs.Newf(errs.InvalidArgument, "请输入账号和密码")
	}
	if err := s.connect(address, certificate); err != nil {
		return nil, Profile{}, err
	}
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		return nil, Profile{}, err
	}
	var login struct {
		Token   string  `json:"token"`
		Profile Profile `json:"profile"`
	}
	if err := s.request(ctx, http.MethodPost, "/auth/login", bytes.NewReader(body), &login); err != nil {
		return nil, Profile{}, err
	}
	if login.Token == "" {
		return nil, Profile{}, errors.New("远端服务没有返回登录凭据")
	}
	s.token = login.Token
	if login.Profile.Username == "" {
		login.Profile = Profile{Username: username, Avatar: "😅"}
	}
	// 登录后还要向服务端取得私有仓库地址，才能确定本机该读哪一份任务
	targets, err := s.list(ctx)
	if err != nil {
		s.clear()
		return nil, Profile{}, err
	}
	if err := s.bindAccount(login.Profile, targets); err != nil {
		s.clear()
		return nil, Profile{}, err
	}
	if saved := s.remembered; saved != nil && saved.origin == s.server {
		if err := saved.store.save(s.server, s.token); err != nil {
			_ = s.request(ctx, http.MethodPost, "/auth/logout", nil, nil)
			s.clear()
			return nil, Profile{}, errs.Newf(errs.IO, "无法保存本机登录凭据")
		}
	}
	return targets, login.Profile, nil
}

func (s *RemoteSession) connect(address, certificate string) error {
	origin, err := remoteOrigin(address)
	if err != nil {
		return err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if certificate != "" {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM([]byte(certificate)) {
			return errs.Wrap(errors.New("请选择 PEM 格式的服务端证书"), errs.InvalidArgument)
		}
	}
	s.client = &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{TLSClientConfig: cfg},
	}
	s.server = origin
	return nil
}

func (s *RemoteSession) clear() {
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
	s.client = nil
	s.targets = nil
	s.workspace = Workspace{}
	s.generation++
	s.passwords = nil
	s.profile = Profile{}
	s.server, s.token = "", ""
}

// List 返回当前账号有权使用的完整仓库地址
func (s *RemoteSession) List(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(ctx)
}

func (s *RemoteSession) list(ctx context.Context) ([]string, error) {
	if s.token == "" {
		return nil, errs.New(errs.RemoteLoginRequired)
	}
	var repos []struct {
		ID string `json:"id"`
	}
	if err := s.request(ctx, http.MethodGet, "/repos", nil, &repos); err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(repos))
	for _, repo := range repos {
		if !remoteID.MatchString(repo.ID) {
			return nil, errors.New("远端服务返回了无效的仓库标识")
		}
		targets = append(targets, s.server+"/repos/"+repo.ID)
	}
	if s.workspace.target != "" && (len(targets) == 0 || targets[0] != s.workspace.target) {
		return nil, errors.Join(s.expire(), errs.New(errs.RemoteLoginRequired))
	}
	s.targets = slices.Clone(targets)
	return targets, nil
}

// OpenRemote 只将令牌发送给本次登录列出的仓库，任务文件不能指定另一个主机
func (s *RemoteSession) OpenRemote(target string) (*repository.Remote, error) {
	return s.openRemote(s.Workspace(), target)
}

func (s *RemoteSession) openRemote(w Workspace, target string) (*repository.Remote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace != w || !slices.Contains(s.targets, target) {
		return nil, errs.New(errs.RemoteLoginRequired)
	}
	token := s.token
	store := repository.NewRemote(s.client, target, token)
	store.OnUnauthorized = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		// 请求发出后用户可能已经换了账号，旧令牌收到的 401 不能让新账号退出登录
		if s.token == token {
			_ = s.expire()
		}
	}
	return store, nil
}

func (s *RemoteSession) openRepository(w Workspace, path string) (repository.EncryptedStore, error) {
	if strings.HasPrefix(path, "https://") {
		return s.openRemote(w, path)
	}
	return repository.OpenLocal(path)
}

func (s *RemoteSession) request(ctx context.Context, method, path string, body io.Reader, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, s.server+path, body)
	if err != nil {
		return errs.Newf(errs.InvalidArgument, "服务地址无效")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) {
			return errors.New("远端服务证书校验失败")
		}
		return errors.New("无法连接远端服务，请检查网络")
	}
	defer func() { _ = resp.Body.Close() }()
	return s.readResponse(resp, result)
}

func (s *RemoteSession) readResponse(resp *http.Response, result any) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		// 同一个 401 在登录时表示凭据错误，带令牌访问时表示会话失效
		if s.token == "" {
			return errors.New("账号或密码错误")
		}
		return errors.Join(s.expire(), errs.Newf(errs.RemoteLoginRequired, "会话已过期，请重新登录"))
	case http.StatusConflict:
		return errors.New("用户名、邮箱或手机号已被使用")
	case http.StatusBadRequest:
		return errors.New("请检查账号、联系方式和资料格式")
	case http.StatusNotFound:
		return errors.New("当前服务尚未支持账号注册或资料编辑")
	case http.StatusCreated, http.StatusNoContent:
		if result == nil {
			return nil
		}
		return errors.New("远端服务未返回账号资料")
	case http.StatusOK:
		if result == nil || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result) != nil {
			return errors.New("远端服务响应格式错误")
		}
		return nil
	default:
		return errs.Newf(errs.IO, "远端服务请求失败（HTTP %d）", resp.StatusCode)
	}
}
