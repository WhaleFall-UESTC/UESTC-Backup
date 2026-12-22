package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc64"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"client/internal/errs"
	"client/internal/repository"
)

// RepositoryRestoreOptions 控制一次整版还原
type RepositoryRestoreOptions struct {
	Password string
	Progress func(Progress)
}

// RestoreRepository 校验并还原指定版本到已有空目录
func RestoreRepository(ctx context.Context, local *repository.Local, id repository.VersionID, dst string, opts RepositoryRestoreOptions) (UnpackResult, error) {
	var result UnpackResult
	codec, err := local.Unlock(ctx, opts.Password, false)
	if err != nil {
		return result, err
	}
	version, err := local.ReadVersion(ctx, id)
	if err != nil {
		return result, errs.Wrap(err, errs.Corrupted)
	}
	plain, err := codec.OpenManifest(version)
	if err != nil {
		return result, err
	}
	var manifest repositoryManifest
	if err := json.Unmarshal(plain, &manifest); err != nil {
		return result, errs.Wrap(err, errs.Corrupted)
	}
	if err := validateRepositoryManifest(manifest, version.BlockIDs); err != nil {
		return result, err
	}
	root, err := repositoryRestoreTarget(local, dst)
	if err != nil {
		return result, err
	}
	defer func() { _ = root.Close() }()
	restore := repositoryRestorer{local: local, codec: codec, root: root}
	return restore.all(ctx, manifest, opts.Progress)
}

func (r repositoryRestorer) all(ctx context.Context, manifest repositoryManifest, report func(Progress)) (UnpackResult, error) {
	var result UnpackResult
	root := r.root
	progress := Progress{Phase: PhaseRestoring}
	for _, r := range manifest.Records {
		if r.Kind == KindFile {
			progress.TotalFiles++
			progress.TotalBytes += r.Size
		}
	}
	if report != nil {
		report(progress)
	}
	slices.SortFunc(manifest.Records, func(a, b repositoryRecord) int { return strings.Compare(a.Path, b.Path) })
	for _, rec := range manifest.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		switch rec.Kind {
		case KindDir:
			if err := root.Mkdir(rec.Path, 0700); err != nil {
				return result, err
			}
		case KindSymlink:
			result.Unsupported = append(result.Unsupported, rec.Path)
		case KindFile:
			if err := r.file(ctx, rec); err != nil {
				return result, err
			}
			result.Restored++
			result.Bytes += rec.Size
			progress.Path = rec.Path
			progress.DoneFiles = result.Restored
			progress.DoneBytes = result.Bytes
			if report != nil {
				report(progress)
			}
		}
	}
	return result, restoreDirectoryAttrs(ctx, root, manifest.Records)
}

func restoreDirectoryAttrs(ctx context.Context, root *os.Root, records []repositoryRecord) error {
	for _, r := range slices.Backward(records) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.Kind == KindDir {
			if err := applyRepositoryAttrs(root, r.Path, r.Entry); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func repositoryRestoreTarget(local *repository.Local, dst string) (*os.Root, error) {
	if strings.TrimSpace(dst) == "" {
		return nil, errs.ErrInvalidArgument
	}
	target, err := filepath.EvalSymlinks(dst)
	if err != nil {
		return nil, err
	}
	repo, err := filepath.EvalSymlinks(local.Path())
	if err != nil {
		return nil, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(repo, target); err == nil && filepath.IsLocal(rel) {
		return nil, errs.ErrInvalidArgument.At(dst)
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err == nil {
		var entries []string
		entries, err = f.Readdirnames(1)
		_ = f.Close()
		if len(entries) > 0 {
			err = errs.ErrInvalidArgument.At(dst)
		}
	}
	if err != nil && !errors.Is(err, io.EOF) {
		_ = root.Close()
		return nil, err
	}
	return root, nil
}

type repositoryRestorer struct {
	local *repository.Local
	codec *repository.Codec
	root  *os.Root
}

func (r repositoryRestorer) file(ctx context.Context, rec repositoryRecord) error {
	var suffix [16]byte
	rand.Read(suffix[:])
	temp := path.Join(path.Dir(rec.Path), ".restore-"+hex.EncodeToString(suffix[:]))
	out, err := r.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = r.root.Remove(temp) }()
	err = r.writeFile(ctx, out, rec)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.root.Link(temp, rec.Path); err != nil {
		return err
	}
	if err := r.root.Remove(temp); err != nil {
		return err
	}
	return applyRepositoryAttrs(r.root, rec.Path, rec.Entry)
}

func (r repositoryRestorer) writeFile(ctx context.Context, out *os.File, rec repositoryRecord) error {
	crc := crc64.New(crcTable)
	remaining := rec.Size
	for _, id := range rec.Blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := readRepositoryBlock(ctx, r.local, r.codec, id)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errs.Wrap(err, errs.Corrupted).At(rec.Path)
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
	return out.Sync()
}

func applyRepositoryAttrs(root *os.Root, name string, e Entry) error {
	if !e.ModTime.IsZero() {
		if err := root.Chtimes(name, e.ModTime, e.ModTime); err != nil {
			return err
		}
	}
	return root.Chmod(name, e.Mode)
}
