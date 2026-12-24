package repository

import (
	"context"
	"io"
	"time"
)

// BlockID 是原始块 SHA-256 的小写十六进制表示
type BlockID string

// VersionID 由客户端生成，重试提交时保持不变
type VersionID string

// VersionInfo 是列出版本时公开的元数据
type VersionInfo struct {
	ID        VersionID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

// Version 的清单保存路径与文件内的块顺序，BlockIDs 只记录引用集合
type Version struct {
	Info     VersionInfo `json:"info"`
	BlockIDs []BlockID   `json:"block_ids"`
	Manifest []byte      `json:"manifest"`
}

// Store 作用于单个仓库，清单和块内容对存储端不透明
type Store interface {
	// MissingBlocks 返回去重并按 ID 排序的缺块列表
	MissingBlocks(ctx context.Context, ids []BlockID) ([]BlockID, error)
	// PutBlock 原样保存完整块，重传保留首次完整写入的内容
	PutBlock(ctx context.Context, id BlockID, src io.Reader) error
	// OpenBlock 由调用方关闭返回的流，缺块返回 fs.ErrNotExist
	OpenBlock(ctx context.Context, id BlockID) (io.ReadCloser, error)
	// CommitVersion 只发布引用齐全的版本，同 ID 重试时按块集合和清单判等
	CommitVersion(ctx context.Context, version Version) error
	// ListVersions 按时间倒序列出已提交版本，同时间按 ID 升序
	ListVersions(ctx context.Context) ([]VersionInfo, error)
	// ReadVersion 返回规范化的块集合及原始清单，缺失返回 fs.ErrNotExist
	ReadVersion(ctx context.Context, id VersionID) (Version, error)
}

// EncryptedStore 在客户端解锁仓库，存取层只接收密文
type EncryptedStore interface {
	Store
	Unlock(ctx context.Context, password string, initialize bool) (*Codec, error)
}
