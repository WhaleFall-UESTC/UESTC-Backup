package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	inside := filepath.Join(local.Path(), "missing", "restore")
	if _, err := RestoreRepository(ctx, local, id, inside, opts); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("RestoreRepository(inside repository) = %v, want invalid argument", err)
	}
	if _, err := os.Stat(filepath.Dir(inside)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat(%q) = %v, want not exist", filepath.Dir(inside), err)
	}
	// 目标非空和归档还原一样报 TargetNotEmpty；落在仓库里面才是 InvalidArgument
	if _, err := RestoreRepository(ctx, local, id, src, opts); !errors.Is(err, errs.ErrTargetNotEmpty) {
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

// repositorySampleBytes 返回 8 MiB 的样本，前后两个块的内容不同
func repositorySampleBytes() []byte {
	return append(bytes.Repeat([]byte{'A'}, repositoryBlockSize), bytes.Repeat([]byte{'B'}, repositoryBlockSize)...)
}

func TestRepositoryBackupStoresChangedBlocksOnly(t *testing.T) {
	src := t.TempDir()
	note := []byte("笔记")
	sample := repositorySampleBytes()
	// 副本.bin 和 样本.bin 内容相同，两个文件共用同一组块
	for name, data := range map[string][]byte{"样本.bin": sample, "副本.bin": sample, "笔记.txt": note} {
		writeFile(t, filepath.Join(src, name), string(data))
	}
	dir := t.TempDir()
	if _, err := repository.InitLocal(dir); err != nil {
		t.Fatal(err)
	}
	id := repositoryBlockID
	blocks := []repository.BlockID{id(note), id(sample[:repositoryBlockSize]), id(sample[repositoryBlockSize:])}
	slices.Sort(blocks)
	versions := repositoryBackup(t, dir, src)
	if got := repositoryBlocks(t, dir); len(versions) != 1 || !slices.Equal(got, blocks) {
		t.Fatalf("first backup: versions = %v, blocks = %v, want 1 version and blocks %v", versions, got, blocks)
	}

	changed := bytes.Clone(sample)
	changed[0] = 'C'
	writeFile(t, filepath.Join(src, "样本.bin"), string(changed))
	if err := os.Remove(filepath.Join(src, "笔记.txt")); err != nil {
		t.Fatal(err)
	}
	blocks = append(blocks, id(changed[:repositoryBlockSize]))
	slices.Sort(blocks)
	versions = repositoryBackup(t, dir, src)
	if got := repositoryBlocks(t, dir); len(versions) != 2 || !slices.Equal(got, blocks) {
		t.Fatalf("second backup: versions = %v, blocks = %v, want 2 versions and blocks %v", versions, got, blocks)
	}

	versions = repositoryBackup(t, dir, src)
	if got := repositoryBlocks(t, dir); len(versions) != 3 || !slices.Equal(got, blocks) {
		t.Fatalf("unchanged backup: versions = %v, blocks = %v, want 3 versions and blocks %v", versions, got, blocks)
	}

	want := map[string][]byte{"样本.bin": sample, "副本.bin": sample, "笔记.txt": note}
	checkFlatFiles(t, restoreRepositoryVersion(t, dir, versions[2].ID), want)
	delete(want, "笔记.txt")
	want["样本.bin"] = changed
	checkFlatFiles(t, restoreRepositoryVersion(t, dir, versions[1].ID), want)
}

func TestRepositoryInterruptedCommitKeepsPriorVersion(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "sample"), "prior")
	writeFile(t, filepath.Join(src, "笔记.txt"), "笔记")
	dir := t.TempDir()
	local, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	opts := PackOptions{Password: "password"}
	if _, err := BackupRepository(ctx, local, src, opts); err != nil {
		t.Fatal(err)
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 1 {
		t.Fatalf("ListVersions() = %v, %v, want the first version", versions, err)
	}
	first := versions[0].ID

	writeFile(t, filepath.Join(src, "sample"), "updated")
	if err := os.Remove(filepath.Join(src, "笔记.txt")); err != nil {
		t.Fatal(err)
	}
	// 最后一个文件读完、版本提交之前取消
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	opts.Progress = func(p Progress) {
		if p.DoneFiles == p.TotalFiles {
			cancel()
		}
	}
	if _, err := BackupRepository(cancelled, local, src, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("BackupRepository(cancelled before commit) = %v, want Canceled", err)
	}
	if versions, err = local.ListVersions(ctx); err != nil || len(versions) != 1 || versions[0].ID != first {
		t.Fatalf("ListVersions() = %v, %v, want only the first version", versions, err)
	}
	// 中断那次写完的块留着，没写完的不留
	blocks := []repository.BlockID{repositoryBlockID([]byte("prior")), repositoryBlockID([]byte("笔记")), repositoryBlockID([]byte("updated"))}
	slices.Sort(blocks)
	if got := repositoryBlocks(t, dir); !slices.Equal(got, blocks) {
		t.Fatalf("blocks after the interrupted backup = %v, want %v", got, blocks)
	}
	want := map[string][]byte{"sample": []byte("prior"), "笔记.txt": []byte("笔记")}
	checkFlatFiles(t, restoreRepositoryVersion(t, dir, first), want)

	if _, err := BackupRepository(ctx, local, src, PackOptions{Password: "password"}); err != nil {
		t.Fatal(err)
	}
	if versions, err = local.ListVersions(ctx); err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions() = %v, %v, want two versions", versions, err)
	}
	// 重试沿用中断那次写好的块
	if got := repositoryBlocks(t, dir); !slices.Equal(got, blocks) {
		t.Fatalf("blocks after the retry = %v, want %v", got, blocks)
	}
	checkFlatFiles(t, restoreRepositoryVersion(t, dir, versions[0].ID), map[string][]byte{"sample": []byte("updated")})
}

// repositoryBackup 备份一次，返回按时间倒序的版本列表
func repositoryBackup(t *testing.T, dir, src string) []repository.VersionInfo {
	t.Helper()
	local, err := repository.OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BackupRepository(context.Background(), local, src, PackOptions{Password: "password"}); err != nil {
		t.Fatalf("BackupRepository() = %v", err)
	}
	versions, err := local.ListVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

// repositoryBlocks 返回仓库里已发布的数据块，排序后便于比较；版本清单不算数据块
func repositoryBlocks(t *testing.T, dir string) []repository.BlockID {
	t.Helper()
	names := entryNames(t, filepath.Join(dir, "blocks"))
	ids := make([]repository.BlockID, len(names))
	for i, name := range names {
		ids[i] = repository.BlockID(name)
	}
	slices.Sort(ids)
	return ids
}

// restoreRepositoryVersion 重开仓库，把一个版本整版还原到新的空目录
func restoreRepositoryVersion(t *testing.T, dir string, id repository.VersionID) string {
	t.Helper()
	local, err := repository.OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, err := RestoreRepository(context.Background(), local, id, dst, RepositoryRestoreOptions{Password: "password"}); err != nil {
		t.Fatalf("RestoreRepository(%s) = %v", id, err)
	}
	return dst
}

// checkFlatFiles 逐字节核对 dir 下一层的文件和 want 一致，多出或少掉文件都算失败
func checkFlatFiles(t *testing.T, dir string, want map[string][]byte) {
	t.Helper()
	for name, data := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("ReadFile(%s) = %v", name, err)
		} else if !bytes.Equal(got, data) {
			t.Errorf("%s: content differs (%d bytes restored, want %d)", name, len(got), len(data))
		}
	}
	if names := entryNames(t, dir); len(names) != len(want) {
		t.Errorf("restored %v, want %d files", names, len(want))
	}
}
