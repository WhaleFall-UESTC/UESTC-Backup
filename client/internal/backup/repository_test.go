package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"client/internal/errs"
	"client/internal/repository"
)

func TestRepositoryBackupFailure(t *testing.T) {
	src := t.TempDir()
	name := filepath.Join(src, "sample")
	writeFile(t, name, "prior")
	local, err := repository.InitLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	opts := PackOptions{Password: "password"}
	if _, err := BackupRepository(ctx, local, src, opts); err != nil {
		t.Fatal(err)
	}
	opts.Progress = func(Progress) {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	skips, err := BackupRepository(ctx, local, src, opts)
	if !errors.Is(err, errs.ErrPartialBackup) || len(skips) != 1 {
		t.Fatalf("BackupRepository(removed file) = %v, %v, want PartialBackup and one skip", skips, err)
	}
	writeFile(t, name, "updated")
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	opts.Progress = func(p Progress) {
		if p.DoneFiles > 0 {
			cancel()
		}
	}
	if _, err := BackupRepository(cancelled, local, src, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("BackupRepository(cancelled before commit) = %v", err)
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 1 {
		t.Fatalf("ListVersions = %v, %v, want only prior version", versions, err)
	}
	dst := t.TempDir()
	if _, err := RestoreRepository(ctx, local, versions[0].ID, dst, RepositoryRestoreOptions{Password: "password"}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "sample")); got != "prior" {
		t.Fatalf("restored %q, want prior", got)
	}
}

func TestRepositoryRestoreFailure(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "sample"), strings.Repeat("a", repositoryBlockSize)+"b")
	local, err := repository.InitLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := BackupRepository(ctx, local, src, PackOptions{Password: "password"}); err != nil {
		t.Fatal(err)
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 1 {
		t.Fatalf("ListVersions = %v, %v", versions, err)
	}
	id := versions[0].ID
	opts := RepositoryRestoreOptions{Password: "password"}
	inside := filepath.Join(local.Path(), "target")
	if err := os.Mkdir(inside, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreRepository(ctx, local, id, inside, opts); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("RestoreRepository(inside repository) = %v", err)
	}
	if _, err := RestoreRepository(ctx, local, id, src, opts); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("RestoreRepository(nonempty) = %v", err)
	}
	block := filepath.Join(local.Path(), "blocks", string(repositoryBlockID([]byte("b"))))
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, err := RestoreRepository(ctx, local, id, dst, opts); !errors.Is(err, errs.ErrCorrupted) {
		t.Fatalf("RestoreRepository(missing block) = %v", err)
	}
	if names := entryNames(t, dst); len(names) != 0 {
		t.Fatalf("partial file left behind: %v", names)
	}
}

func TestRepositoryManifestPaths(t *testing.T) {
	cases := [][]string{{"../outside"}, {"name", "name"}, {"file", "file/child"}}
	if runtime.GOOS == "windows" {
		cases = append(cases, []string{"File", "file"}, []string{"file."}, []string{"CON.txt"})
	}
	for _, names := range cases {
		manifest := repositoryManifest{Format: 1}
		for _, name := range names {
			manifest.Records = append(manifest.Records, repositoryRecord{Entry: Entry{Path: name, Kind: KindFile}})
		}
		if err := validateRepositoryManifest(manifest, nil); !errors.Is(err, errs.ErrCorrupted) {
			t.Errorf("validateRepositoryManifest(%v) = %v, want Corrupted", names, err)
		}
	}
}

func TestRepositoryRestoreRoundTrip(t *testing.T) {
	for _, algo := range []Algorithm{AlgorithmNone, AlgorithmHuffman, AlgorithmLZ77} {
		src := t.TempDir()
		writeFile(t, filepath.Join(src, "中文"), string(bytes.Repeat([]byte("a"), (4<<20)+1)))
		writeFile(t, filepath.Join(src, "空文件"), "")
		writeFile(t, filepath.Join(src, "整块"), strings.Repeat("b", repositoryBlockSize))
		if err := os.Mkdir(filepath.Join(src, "空目录"), 0700); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		local, err := repository.InitLocal(dir)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if _, err := BackupRepository(ctx, local, src, PackOptions{Algorithm: algo, Password: "correct"}); err != nil {
			t.Fatal(err)
		}
		local, err = repository.OpenLocal(dir)
		if err != nil {
			t.Fatal(err)
		}
		versions, err := local.ListVersions(ctx)
		if err != nil || len(versions) != 1 {
			t.Fatalf("ListVersions = %v, %v", versions, err)
		}
		dst := t.TempDir()
		id := versions[0].ID
		if _, err := RestoreRepository(ctx, local, id, dst, RepositoryRestoreOptions{Password: "wrong"}); !errors.Is(err, errs.ErrWrongPassword) {
			t.Fatalf("RestoreRepository(wrong) = %v", err)
		}
		if names := entryNames(t, dst); len(names) != 0 {
			t.Fatalf("wrong password wrote %v", names)
		}
		if _, err := RestoreRepository(ctx, local, id, dst, RepositoryRestoreOptions{Password: "correct"}); err != nil {
			t.Fatal(err)
		}
		if err := diffTree(src, dst); err != nil {
			t.Fatal(err)
		}
	}
}
