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
	"strings"
	"sync"
	"time"

	"client/internal/errs"
)

// RemoteSession 将令牌限定在一次登录的服务地址，切换账号和刷新仓库串行执行
type RemoteSession struct {
	mu     sync.Mutex
	client *http.Client
	server string
	token  string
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
func (s *RemoteSession) Login(ctx context.Context, address, username, password, certificate string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
	origin, err := remoteOrigin(address)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return nil, errs.Wrap(errors.New("请输入账号和密码"), errs.InvalidArgument)
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if certificate != "" {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM([]byte(certificate)) {
			return nil, errs.Wrap(errors.New("请选择 PEM 格式的服务端证书"), errs.InvalidArgument)
		}
	}
	s.client = &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{TLSClientConfig: cfg},
	}
	s.server = origin
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		return nil, err
	}
	var login struct {
		Token string `json:"token"`
	}
	if err := s.request(ctx, http.MethodPost, "/auth/login", bytes.NewReader(body), &login); err != nil {
		return nil, err
	}
	if login.Token == "" {
		return nil, errors.New("远端服务没有返回登录凭据")
	}
	s.token = login.Token
	targets, err := s.list(ctx)
	if err != nil {
		s.clear()
	}
	return targets, err
}

// Forget 切换账号时立即丢弃当前凭据
func (s *RemoteSession) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
}

func (s *RemoteSession) clear() {
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
	s.client = nil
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
	return targets, nil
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
			return errors.New("证书校验失败，请检查服务地址和受信任的证书")
		}
		return errors.New("无法连接远端服务，请检查地址和网络")
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		if s.token == "" {
			return errors.New("账号或密码错误")
		}
		s.clear()
		return errs.Wrap(errors.New("会话已过期，请重新登录"), errs.RemoteLoginRequired)
	case http.StatusOK:
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result) != nil {
			return errors.New("远端服务响应格式错误")
		}
		return nil
	default:
		return errs.Newf(errs.IO, "远端服务请求失败（HTTP %d）", resp.StatusCode)
	}
}
