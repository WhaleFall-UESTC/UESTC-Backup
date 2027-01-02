package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"

	"client/internal/errs"
)

// Remote 绑定一次作业开始时选定的仓库和会话
type Remote struct {
	client *http.Client
	target string
	token  string
	// OnUnauthorized 只通知建立此仓库连接的会话
	OnUnauthorized    func()
	UploadedBlocks    int
	UploadedManifests int
}

// NewRemote 复用登录时的证书信任和重定向策略，上传超时按单个对象计算
func NewRemote(client *http.Client, target, token string) *Remote {
	return &Remote{
		client: &http.Client{
			Transport:     client.Transport,
			CheckRedirect: client.CheckRedirect,
			Timeout:       2 * time.Minute,
		},
		target: target,
		token:  token,
	}
}

func (r *Remote) request(ctx context.Context, method, path string, body io.Reader, want int) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.target+path, body)
	if err != nil {
		return nil, errs.ErrInvalidArgument
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errs.Wrap(errors.New("远端仓库连接中断，请检查网络后重试"), errs.IO)
	}
	// 200 的正文由调用方读取并关闭。上传成功通常只回 204，这里就能关闭响应体
	if resp.StatusCode == want && want == http.StatusOK {
		return resp.Body, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode == want {
		return nil, nil
	}
	if resp.StatusCode == http.StatusUnauthorized && r.OnUnauthorized != nil {
		r.OnUnauthorized()
	}
	return nil, remoteStatusError(method, path, resp.StatusCode)
}

func remoteStatusError(method, path string, status int) error {
	switch status {
	case http.StatusUnauthorized:
		return errs.Wrap(errors.New("会话已过期，请重新登录"), errs.RemoteLoginRequired)
	case http.StatusBadGateway:
		return errs.Wrap(errors.New("远端服务暂不可用，请检查网络和服务状态后重试"), errs.IO)
	case http.StatusInsufficientStorage:
		return errs.Wrap(errors.New("远端仓库空间不足，请释放空间后重试"), errs.IO)
	case http.StatusMethodNotAllowed:
		if method == http.MethodDelete {
			return errors.New("当前服务端不支持删除版本，请更新服务端")
		}
		return errors.New("服务端不支持此操作")
	case http.StatusNotFound:
		return fs.ErrNotExist
	case http.StatusConflict:
		if path == "/encryption" {
			return fs.ErrExist
		}
		return errors.New("仓库缺块或版本 ID 冲突，版本未提交")
	default:
		return fmt.Errorf("远端仓库请求失败（HTTP %d）", status)
	}
}

// Unlock 使用仓库的公开参数在本机派生密钥，首次写入冲突时改用已发布的参数
func (r *Remote) Unlock(ctx context.Context, password string, initialize bool) (*Codec, error) {
	if password == "" {
		return nil, errs.ErrWrongPassword
	}
	// 登录令牌用于取得仓库参数，仓库口令只在本机用来计算密钥，两者不能互相替代
	data, err := r.request(ctx, http.MethodGet, "/encryption", nil, http.StatusOK)
	if errors.Is(err, fs.ErrNotExist) && initialize {
		codec, raw, err := newMetadata(password)
		if err != nil {
			return nil, err
		}
		_, err = r.request(ctx, http.MethodPut, "/encryption", bytes.NewReader(raw), http.StatusNoContent)
		if errors.Is(err, fs.ErrExist) {
			// 另一台设备先初始化了仓库，丢弃本次生成的参数，重新读取仓库里已有的那份
			return r.Unlock(ctx, password, false)
		}
		if err != nil {
			return nil, err
		}
		return codec, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errs.ErrCorrupted
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = data.Close() }()
	return decodeMetadata(ctx, data, password)
}

// PutBlock 上传已封装的完整块
func (r *Remote) PutBlock(ctx context.Context, id BlockID, src io.Reader) error {
	if !validID(string(id), 64) {
		return errs.ErrInvalidArgument
	}
	if _, err := r.request(ctx, http.MethodPut, "/blocks/"+string(id), src, http.StatusNoContent); err != nil {
		return err
	}
	r.UploadedBlocks++
	return nil
}

// OpenBlock 返回密文流，由调用方关闭
func (r *Remote) OpenBlock(ctx context.Context, id BlockID) (io.ReadCloser, error) {
	if !validID(string(id), 64) {
		return nil, errs.ErrInvalidArgument
	}
	return r.request(ctx, http.MethodGet, "/blocks/"+string(id), nil, http.StatusOK)
}

func (r *Remote) json(ctx context.Context, path string, body, result any) error {
	method := http.MethodGet
	var src io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		src = bytes.NewReader(raw)
		method = http.MethodPost
	}
	if result == nil {
		_, err := r.request(ctx, method, path, src, http.StatusNoContent)
		return err
	}
	data, err := r.request(ctx, method, path, src, http.StatusOK)
	if err != nil {
		return err
	}
	defer func() { _ = data.Close() }()
	const maxJSON = 160 << 20
	raw, err := io.ReadAll(io.LimitReader(data, maxJSON+1))
	if err != nil {
		return err
	}
	if len(raw) > maxJSON || json.Unmarshal(raw, result) != nil {
		return errs.ErrCorrupted
	}
	return nil
}

// MissingBlocks 只提交去重后的块 ID
func (r *Remote) MissingBlocks(ctx context.Context, ids []BlockID) ([]BlockID, error) {
	var reply struct {
		Missing []BlockID `json:"missing"`
	}
	query := map[string][]BlockID{"block_ids": sortedBlocks(ids)}
	if err := r.json(ctx, "/blocks/missing", query, &reply); err != nil {
		return nil, err
	}
	// 空数组表示一个块都不缺。字段缺失或为 null 时不能据此跳过上传
	if reply.Missing == nil {
		return nil, errs.ErrCorrupted
	}
	return reply.Missing, nil
}

// CommitVersion 提交密文清单，空版本也显式发送空引用集合
func (r *Remote) CommitVersion(ctx context.Context, v Version) error {
	v.BlockIDs = sortedBlocks(v.BlockIDs)
	if err := r.json(ctx, "/versions", v, nil); err != nil {
		return err
	}
	r.UploadedManifests++
	return nil
}

// ListVersions 读取当前账号已提交的版本
func (r *Remote) ListVersions(ctx context.Context) ([]VersionInfo, error) {
	var list []VersionInfo
	if err := r.json(ctx, "/versions", nil, &list); err != nil {
		return nil, err
	}
	if list == nil {
		return nil, errs.ErrCorrupted
	}
	seen := make(map[VersionID]bool, len(list))
	for _, info := range list {
		if !validID(string(info.ID), 32) || info.CreatedAt.IsZero() || seen[info.ID] {
			return nil, errs.ErrCorrupted
		}
		seen[info.ID] = true
	}
	// 保留策略从第一项开始数最新版本，不能依赖服务端返回的先后顺序
	sortVersions(list)
	return list, nil
}

// DeleteVersion 只向当前仓库提交指定的版本 ID
func (r *Remote) DeleteVersion(ctx context.Context, id VersionID) error {
	if err := ValidateVersionID(id); err != nil {
		return err
	}
	_, err := r.request(ctx, http.MethodDelete, "/versions/"+string(id), nil, http.StatusNoContent)
	return err
}

// ReadVersion 防止其他版本的有效清单被当成所选版本
func (r *Remote) ReadVersion(ctx context.Context, id VersionID) (Version, error) {
	var v Version
	if err := ValidateVersionID(id); err != nil {
		return v, err
	}
	if err := r.json(ctx, "/versions/"+string(id), nil, &v); err != nil {
		return Version{}, err
	}
	if v.Info.ID != id {
		return Version{}, errs.ErrCorrupted
	}
	return v, nil
}
