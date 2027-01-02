package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc64"
	"io"
	"os"
	"path/filepath"
	"time"

	"client/internal/errs"
	"client/internal/repository"
)

// BackupRepository 将源目录备份为仓库版本
//
//nolint:revive // 保留已有调用入口
func BackupRepository(ctx context.Context, store repository.EncryptedStore, src string, opts PackOptions) ([]Skip, error) {
	_, skips, err := PackRepository(ctx, store, src, nil, opts)
	return skips, err
}

// PackRepository 使用预览的筛选规则生成仓库版本，分别返回主动排除和漏读记录
func PackRepository(ctx context.Context, store repository.EncryptedStore, src string, filter *Filter, opts PackOptions) ([]string, []Skip, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if !opts.Algorithm.compressible() {
		return nil, nil, errs.ErrInvalidArgument
	}
	source, err := filepath.EvalSymlinks(src)
	if err != nil {
		return sourceFailure(src, err)
	}
	if local, ok := store.(*repository.Local); ok {
		repo, err := filepath.EvalSymlinks(local.Path())
		if err != nil {
			return nil, nil, err
		}
		if err := CheckDestination(repo, source); err != nil {
			return nil, nil, err
		}
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return sourceFailure(src, err)
	}
	defer func() { _ = root.Close() }()
	var rules Filter
	if filter != nil {
		rules = *filter
	}
	entries, excluded, skips, err := ScanFiltered(source, rules)
	if errors.Is(err, errs.ErrInvalidArgument) {
		return nil, nil, err
	}
	if err != nil {
		return sourceFailure(src, err)
	}
	release, err := lockRepository(ctx, store)
	if err != nil {
		return excluded, skips, err
	}
	defer release()
	codec, err := store.Unlock(ctx, opts.Password, !opts.RequireExistingRepository)
	if err != nil {
		return excluded, skips, err
	}
	// 每次备份都生成一份完整的文件清单，只有仓库缺少的数据块才需要上传
	pack := repositoryPacker{store: store, codec: codec, algorithm: opts.Algorithm, seen: make(map[repository.BlockID]struct{})}
	skips, err = pack.snapshot(ctx, root, entries, skips, opts.Progress)
	return excluded, skips, err
}

// 远端对象由服务端原子发布，只有本地仓库会与版本删除共用文件锁
func lockRepository(ctx context.Context, store repository.Store) (func(), error) {
	local, ok := store.(*repository.Local)
	if !ok {
		return func() {}, nil
	}
	lock, err := local.LockOperation(ctx)
	if err != nil {
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

//nolint:funlen // 先完成所有节点再发布版本
func (p *repositoryPacker) snapshot(ctx context.Context, root *os.Root, entries []Entry, skips []Skip, report func(Progress)) ([]Skip, error) {
	manifest := repositoryManifest{Format: 1}
	files, size := countEntries(entries)
	progress := Progress{Phase: PhasePacking, TotalFiles: files, TotalBytes: size}
	if report != nil {
		report(progress)
	}
	var readOK bool
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return skips, err
		}
		record := repositoryRecord{Entry: e}
		record.Mode = e.Mode.Perm()
		switch e.Kind {
		case KindFile:
			readErr, err := p.file(ctx, root, &record)
			if err != nil {
				return skips, err
			}
			if readErr != nil {
				skips = append(skips, Skip{Path: e.Path, Err: readErr})
				continue
			}
			progress.Path = e.Path
			progress.DoneFiles++
			progress.DoneBytes += e.Size
			if report != nil {
				report(progress)
			}
		case KindSymlink:
			link, err := root.Readlink(filepath.FromSlash(e.Path))
			if err == nil && int64(len(link)) != e.Size {
				err = errSourceChanged
			}
			if err != nil {
				skips = append(skips, Skip{Path: e.Path, Err: err})
				continue
			}
			record.Link = link
		case KindDir:
			record.Size = 0
		}
		manifest.Records = append(manifest.Records, record)
		readOK = readOK || e.Kind != KindDir
	}
	if err := ctx.Err(); err != nil {
		return skips, err
	}
	if len(skips) > 0 && !readOK {
		first := skips[0]
		return skips, errs.Wrap(first.Err, errs.PartialBackup).At(first.Path)
	}
	return skips, p.commit(ctx, manifest)
}

var errSourceChanged = errors.New("源文件在备份期间发生变化")

func sourceFailure(path string, err error) ([]string, []Skip, error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		err = errors.New("找不到备份源目录")
	case errors.Is(err, os.ErrPermission):
		err = errors.New("没有权限读取备份源目录")
	}
	return nil, []Skip{{Path: path, Err: err}}, errs.Wrap(err, errs.PartialBackup).At(path)
}

type repositoryPacker struct {
	store     repository.Store
	codec     *repository.Codec
	algorithm Algorithm
	seen      map[repository.BlockID]struct{}
}

func (p *repositoryPacker) file(ctx context.Context, root *os.Root, r *repositoryRecord) (readErr, storeErr error) {
	name := filepath.FromSlash(r.Path)
	before, err := root.Lstat(name)
	if err != nil {
		return err, nil
	}
	if !before.Mode().IsRegular() || before.Size() != r.Size || !before.ModTime().Equal(r.ModTime) {
		return errSourceChanged, nil
	}
	f, err := root.Open(name)
	if err != nil {
		return err, nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return err, nil
	}
	if !os.SameFile(before, opened) {
		return errSourceChanged, nil
	}
	read, readErr, storeErr := p.readChunks(ctx, f, r)
	if readErr != nil || storeErr != nil {
		return readErr, storeErr
	}
	after, err := root.Lstat(name)
	if err != nil {
		return err, nil
	}
	if read != r.Size || !os.SameFile(before, after) || after.Size() != r.Size || !after.ModTime().Equal(r.ModTime) {
		return errSourceChanged, nil
	}
	return nil, nil
}

func (p *repositoryPacker) readChunks(ctx context.Context, f *os.File, r *repositoryRecord) (int64, error, error) {
	crc := crc64.New(crcTable)
	buf := make([]byte, min(repositoryBlockSize, max(1, r.Size)))
	var read int64
	for {
		if err := ctx.Err(); err != nil {
			return read, nil, err
		}
		n, err := io.ReadFull(f, buf)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return read, err, nil
		}
		read += int64(n)
		if read > r.Size {
			return read, errSourceChanged, nil
		}
		if n > 0 {
			raw := buf[:n]
			_, _ = crc.Write(raw)
			id := repositoryBlockID(raw)
			if err := p.block(ctx, id, raw); err != nil {
				return read, nil, err
			}
			r.Blocks = append(r.Blocks, id)
		}
		if err != nil {
			break
		}
	}
	r.CRC64 = crc.Sum64()
	return read, nil, nil
}

func (p *repositoryPacker) block(ctx context.Context, id repository.BlockID, raw []byte) error {
	// 先查本次备份处理过的块。文件按 A、B、A 排列时，第二次遇到 A 省去查缺，调用方仍会记下它的位置
	if _, ok := p.seen[id]; ok {
		return nil
	}
	// 第一次遇到的块也可能已在旧版中。先用原始内容算出的 ID 问仓库缺不缺这一块
	missing, err := p.store.MissingBlocks(ctx, []repository.BlockID{id})
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		// 这次只问了一个 ID，服务端不能要求客户端补传其他块
		if len(missing) != 1 || missing[0] != id {
			return errs.ErrCorrupted
		}
		encoded, err := encodeRepositoryBlock(ctx, raw, p.algorithm)
		if err != nil {
			return err
		}
		sealed, err := p.codec.SealBlock(id, encoded)
		if err != nil {
			return err
		}
		// 只有缺少的块才会编码、加密并上传。上传失败就中止，不能发布引用不全的版本
		if err := p.store.PutBlock(ctx, id, bytes.NewReader(sealed)); err != nil {
			return err
		}
	}
	p.seen[id] = struct{}{}
	return nil
}

func (p *repositoryPacker) commit(ctx context.Context, manifest repositoryManifest) error {
	var id [16]byte
	rand.Read(id[:])
	v := repository.Version{Info: repository.VersionInfo{ID: repository.VersionID(hex.EncodeToString(id[:])), CreatedAt: time.Now().UTC()}}
	// 只统计最终写进清单的文件。中途读失败被跳过的文件可能也上传过块，不能直接拿 seen 当引用表
	referenced := make(map[repository.BlockID]struct{})
	for _, record := range manifest.Records {
		for _, id := range record.Blocks {
			referenced[id] = struct{}{}
		}
	}
	for id := range referenced {
		v.BlockIDs = append(v.BlockIDs, id)
	}
	var err error
	v.Manifest, err = json.Marshal(manifest)
	if err != nil {
		return err
	}
	v.Manifest, err = p.codec.SealManifest(v)
	if err != nil {
		return err
	}
	return p.store.CommitVersion(ctx, v)
}
