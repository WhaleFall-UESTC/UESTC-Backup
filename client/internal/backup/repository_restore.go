package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"client/internal/errs"
	"client/internal/repository"
)

// RepositoryRestoreOptions 控制版本还原，Only 为空时还原整版
type RepositoryRestoreOptions struct {
	Password string
	Progress func(Progress)
	Conflict Conflict
	Only     []string
}

// RestoreRepository 校验整版后将选中的条目还原到已有目录
//
//nolint:funlen // 同一仓库锁覆盖整版校验、恢复和失败回滚
func RestoreRepository(ctx context.Context, store repository.EncryptedStore, id repository.VersionID, dst string, opts RepositoryRestoreOptions) (UnpackResult, error) {
	if !opts.Conflict.known() {
		return UnpackResult{}, errs.Newf(errs.InvalidArgument, "unknown conflict policy %d", opts.Conflict)
	}
	release, err := lockRepository(ctx, store)
	if err != nil {
		return UnpackResult{}, err
	}
	defer release()
	target, protected, err := repositoryRestoreTarget(store, dst)
	if err != nil {
		return UnpackResult{}, err
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		return UnpackResult{}, err
	}
	defer func() { _ = root.Close() }()
	if err := prepareTarget(target, opts.Conflict); err != nil {
		return UnpackResult{}, err
	}

	source, err := openRepositorySource(ctx, store, id, opts.Password)
	if err != nil {
		return UnpackResult{}, err
	}
	if _, err := source.verify(opts.Progress); err != nil {
		return UnpackResult{}, err
	}

	r := restorer{
		source: &repositoryRestoreSource{repositorySource: source, root: root, dst: target},
		name:   string(id), dst: target, conflict: opts.Conflict, only: opts.Only,
		dirs: map[string]bool{target: true},
	}
	source.records = slices.DeleteFunc(source.records, func(rec Record) bool { return !r.selected(rec.Path) })
	if err := checkProtectedRepository(source.records, protected); err != nil {
		return UnpackResult{}, err
	}
	stats := recordStats(source.records)
	if opts.Progress != nil {
		opts.Progress(Progress{Phase: PhaseRestoring, TotalFiles: stats.Files, TotalBytes: stats.Bytes})
	}
	result, err := r.run(ctx, stats, opts.Progress)
	if err != nil {
		return UnpackResult{}, err
	}
	if err := restoreDirectoryAttrs(ctx, root, source.records); err != nil {
		r.undo()
		return UnpackResult{}, err
	}
	return result, nil
}

func repositoryRestoreTarget(store repository.Store, dst string) (string, string, error) {
	if strings.TrimSpace(dst) == "" {
		return "", "", errs.ErrInvalidArgument
	}
	target, err := filepath.EvalSymlinks(dst)
	if err != nil {
		return "", "", err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return "", "", err
	}
	local, ok := store.(*repository.Local)
	if !ok {
		return target, "", nil
	}
	repo, err := filepath.EvalSymlinks(local.Path())
	if err != nil {
		return "", "", err
	}
	if rel, err := filepath.Rel(repo, target); err == nil && filepath.IsLocal(rel) {
		return "", "", errs.ErrInvalidArgument.At(dst)
	}
	rel, err := filepath.Rel(target, repo)
	if err == nil && filepath.IsLocal(rel) {
		return target, filepath.ToSlash(rel), nil
	}
	return target, "", nil
}

// 目标可以是仓库的上级目录，但所选条目不能写入仓库
func checkProtectedRepository(records []Record, protected string) error {
	if protected == "" {
		return nil
	}
	protected = repositoryPathKey(protected)
	for _, rec := range records {
		name := repositoryPathKey(rec.Path)
		if rec.Kind != KindSymlink && (name == protected || strings.HasPrefix(name, protected+"/")) {
			return errs.ErrInvalidArgument.At(rec.Path)
		}
	}
	return nil
}

type repositoryRestoreSource struct {
	*repositorySource
	root *os.Root
	dst  string
}

func (r *repositoryRestoreSource) each(visit func(Record) error) error {
	for _, rec := range r.records {
		if err := visit(rec); err != nil {
			return err
		}
	}
	return r.ctx.Err()
}

func (r *repositoryRestoreSource) skip(Record) error { return nil }

func (r *repositoryRestoreSource) write(rec Record, target string, _ bool) error {
	name, err := filepath.Rel(r.dst, target)
	if err != nil {
		return err
	}
	var suffix [16]byte
	rand.Read(suffix[:])
	temp := filepath.Join(filepath.Dir(name), ".restore-"+hex.EncodeToString(suffix[:]))
	out, err := r.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = r.root.Remove(temp) }()
	err = r.content(rec, out)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := applyRepositoryAttrs(r.root, temp, rec.Entry); err != nil {
		return err
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	return r.root.Rename(temp, name)
}

func restoreDirectoryAttrs(ctx context.Context, root *os.Root, records []Record) error {
	for _, rec := range slices.Backward(records) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rec.Kind == KindDir {
			if err := applyRepositoryAttrs(root, rec.Path, rec.Entry); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func applyRepositoryAttrs(root *os.Root, name string, e Entry) error {
	if !e.ModTime.IsZero() {
		if err := root.Chtimes(name, e.ModTime, e.ModTime); err != nil {
			return err
		}
	}
	return root.Chmod(name, e.Mode)
}
