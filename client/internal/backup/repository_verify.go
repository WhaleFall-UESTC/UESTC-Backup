package backup

import (
	"context"
	"encoding/json"
	"errors"
	"hash/crc64"
	"io"
	"slices"
	"strings"

	"client/internal/errs"
	"client/internal/repository"
)

// BrowseRepository 读出指定版本的文件清单
func BrowseRepository(ctx context.Context, store repository.EncryptedStore, id repository.VersionID, password string) ([]Record, error) {
	source, err := openRepositorySource(ctx, store, id, password)
	if err != nil {
		return nil, err
	}
	return source.records, nil
}

// VerifyRepository 校验指定版本中每个文件的原文长度和 CRC
func VerifyRepository(ctx context.Context, store repository.EncryptedStore, id repository.VersionID, password string, opts VerifyOptions) (Stats, error) {
	release, err := lockRepository(ctx, store)
	if err != nil {
		return Stats{}, err
	}
	defer release()
	source, err := openRepositorySource(ctx, store, id, password)
	if err != nil {
		return Stats{}, err
	}
	return source.verify(opts.Progress)
}

type repositorySource struct {
	ctx     context.Context
	store   repository.Store
	codec   *repository.Codec
	records []Record
	blocks  map[string][]repository.BlockID
}

func openRepositorySource(ctx context.Context, store repository.EncryptedStore, id repository.VersionID, password string) (*repositorySource, error) {
	// 浏览、校验和还原都从选定版本的清单开始。只读操作禁止初始化仓库，避免给已有数据换上新参数
	codec, err := store.Unlock(ctx, password, false)
	if err != nil {
		return nil, err
	}
	version, err := store.ReadVersion(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, repositoryReadError(err, "")
	}
	manifest, err := openRepositoryManifest(codec, version)
	if err != nil {
		return nil, err
	}
	// records 用来展示目录，blocks 按文件路径保存拼接顺序，浏览时还不用下载文件内容
	source := &repositorySource{
		ctx: ctx, store: store, codec: codec,
		records: make([]Record, 0, len(manifest.Records)),
		blocks:  make(map[string][]repository.BlockID, len(manifest.Records)),
	}
	for _, rec := range manifest.Records {
		source.records = append(source.records, Record{Entry: rec.Entry, CRC64: rec.CRC64})
		if rec.Kind == KindFile {
			source.blocks[rec.Path] = rec.Blocks
		}
	}
	slices.SortFunc(source.records, func(a, b Record) int { return strings.Compare(a.Path, b.Path) })
	return source, ctx.Err()
}

func repositoryReadError(err error, path string) error {
	var typed *errs.Error
	// 断网或会话过期时让用户重试或登录，避免把暂时读不到的数据报告为损坏
	if errors.As(err, &typed) && (typed.Code == errs.RemoteLoginRequired || typed.Code == errs.IO) {
		return err
	}
	return errs.Wrap(err, errs.Corrupted).At(path)
}

func openRepositoryManifest(codec *repository.Codec, version repository.Version) (repositoryManifest, error) {
	plain, err := codec.OpenManifest(version)
	if err != nil {
		return repositoryManifest{}, err
	}
	var manifest repositoryManifest
	if err := json.Unmarshal(plain, &manifest); err != nil {
		return repositoryManifest{}, errs.Wrap(err, errs.Corrupted)
	}
	return manifest, validateRepositoryManifest(manifest, version.BlockIDs)
}

func recordStats(records []Record) Stats {
	var stats Stats
	for _, rec := range records {
		if rec.Kind == KindFile {
			stats.Files++
			stats.Bytes += rec.Size
		}
	}
	return stats
}

func (r *repositorySource) verify(report func(Progress)) (Stats, error) {
	totals := recordStats(r.records)
	p := Progress{Phase: PhaseVerifying, TotalFiles: totals.Files, TotalBytes: totals.Bytes}
	for _, rec := range r.records {
		if rec.Kind != KindFile {
			continue
		}
		if err := r.content(rec, io.Discard); err != nil {
			return Stats{}, err
		}
		p.Path = rec.Path
		p.DoneFiles++
		p.DoneBytes += rec.Size
		if report != nil {
			report(p)
		}
	}
	return totals, r.ctx.Err()
}

func (r *repositorySource) content(rec Record, out io.Writer) error {
	ctx := r.ctx
	crc := crc64.New(crcTable)
	remaining := rec.Size
	for _, id := range r.blocks[rec.Path] {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 按清单中的顺序读取，包括重复的块。A、B、A 要写三段，最后再核对整个文件的长度和 CRC64
		raw, err := readRepositoryBlock(ctx, r.store, r.codec, id)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return repositoryReadError(err, rec.Path)
		}
		if int64(len(raw)) != min(repositoryBlockSize, remaining) {
			return errs.ErrCorrupted.At(rec.Path)
		}
		_, _ = crc.Write(raw)
		if _, err := out.Write(raw); err != nil {
			return err
		}
		remaining -= int64(len(raw))
	}
	if remaining != 0 || crc.Sum64() != rec.CRC64 {
		return errs.ErrCorrupted.At(rec.Path)
	}
	return ctx.Err()
}
