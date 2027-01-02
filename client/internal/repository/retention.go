package repository

import (
	"math"
	"time"

	"client/internal/errs"
)

// Retention 的零值让旧任务继续保留全部版本
type Retention struct {
	Mode  string `json:"mode"`
	Value int    `json:"value"`
}

// Validate 拒绝不完整的策略，避免把无效输入解释成清空仓库
func (p Retention) Validate() error {
	switch p.Mode {
	case "", "all":
		if p.Value == 0 {
			return nil
		}
	case "count", "days":
		if p.Value > 0 && p.Value <= math.MaxInt32 {
			return nil
		}
	}
	return errs.Newf(errs.InvalidArgument, "请选择保留全部，或填写有效的正整数作为保留版数或天数")
}

// Expired 按 ListVersions 的时间倒序选取到期版本，至少留一版
func (p Retention) Expired(versions []VersionInfo, now time.Time) ([]VersionInfo, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	switch p.Mode {
	case "count":
		// 例如共有五版、保留两版，就跳过最新的两版。总共只有一版时返回空列表
		return versions[min(p.Value, len(versions)):], nil
	case "days":
		// 按 UTC 回退整天，避免夏令时和 time.Duration 的范围影响边界
		cutoff := now.UTC().AddDate(0, 0, -p.Value)
		for i, v := range versions {
			// 恰好到达截止时间的版本仍保留。即使全部超过期限，也跳过排在首位的最新版
			if i > 0 && v.CreatedAt.Before(cutoff) {
				return versions[i:], nil
			}
		}
	}
	return nil, nil
}
