package backup

import (
	"bytes"
	"context"
	"errors"
	"hash/crc64"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"client/internal/errs"
)

// 每一版都能单独打开：记录按路径排好，大小和原文 CRC-64/ECMA 与备份时一致，两版内容各自独立
func TestRepositoryBrowseListsEachVersion(t *testing.T) {
	dir, first, second := twoVersionRepository(t, AlgorithmNone)
	ids := repositoryVersionIDs(t, dir)
	if len(ids) != 2 {
		t.Fatalf("repository holds %d versions, want 2", len(ids))
	}
	local := openedRepository(t, dir)
	table := crc64.MakeTable(crc64.ECMA)
	for i, tree := range []repositoryTree{second, first} {
		records, err := BrowseRepository(context.Background(), local, ids[i], repositoryTestPassword)
		if err != nil {
			t.Fatalf("BrowseRepository(version %d) error = %v", i, err)
		}
		got := make([]string, len(records))
		for j, r := range records {
			got[j] = r.Path
			data, ok := tree[r.Path]
			switch {
			case r.Path == "docs" || r.Path == "docs/sub" || r.Path == "空目录":
				if r.Kind != KindDir {
					t.Errorf("version %d: %q is kind %d, want a directory", i, r.Path, r.Kind)
				}
			case !ok:
				t.Errorf("version %d lists %q, which is not in the version", i, r.Path)
			case r.Kind != KindFile || r.Size != int64(len(data)) || r.CRC64 != crc64.Checksum(data, table):
				t.Errorf("version %d: %q is kind %d, %d bytes, CRC64 %#x; want a file of %d bytes with CRC64 %#x",
					i, r.Path, r.Kind, r.Size, r.CRC64, len(data), crc64.Checksum(data, table))
			}
		}
		if !slices.IsSorted(got) {
			t.Errorf("version %d: records are not sorted by path: %v", i, got)
		}
		want := append(treePaths(tree), "docs", "docs/sub", "空目录")
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("version %d lists %v, want %v", i, got, want)
		}
	}
	if records, err := BrowseRepository(context.Background(), local, ids[1], "wrong"); !errors.Is(err, errs.ErrWrongPassword) || records != nil {
		t.Fatalf("BrowseRepository(wrong password) = %v, %v, want wrong password and no records", records, err)
	}
}

// 校验把每个文件读回来，和清单里的原文 CRC-64/ECMA 对账。
// 缺块、块被改坏、清单里的校验值不对，都报 Corrupted 并指出是哪个文件
func TestRepositoryVerifyChecksOriginalCRC(t *testing.T) {
	dir, first, _ := twoVersionRepository(t, AlgorithmNone)
	id := repositoryVersionIDs(t, dir)[1]
	local := openedRepository(t, dir)
	ctx := context.Background()
	files, size := treeTotals(first)

	var last Progress
	stats, err := VerifyRepository(ctx, local, id, repositoryTestPassword, VerifyOptions{Progress: func(p Progress) { last = p }})
	if err != nil {
		t.Fatalf("VerifyRepository() error = %v", err)
	}
	if stats.Files != files || stats.Bytes != size || last.Phase != PhaseVerifying || last.DoneFiles != files || last.DoneBytes != size {
		t.Fatalf("VerifyRepository() = %+v, last progress %+v; want %d files, %d bytes and a matching final progress", stats, last, files, size)
	}
	if _, err := VerifyRepository(ctx, local, id, "wrong", VerifyOptions{}); !errors.Is(err, errs.ErrWrongPassword) {
		t.Fatalf("VerifyRepository(wrong password) error = %v", err)
	}

	// 块文件被改坏一个字节
	block := filepath.Join(dir, "blocks", string(repositoryBlockID(first["docs/sub/c.txt"])))
	sealed, err := os.ReadFile(block)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Clone(sealed)
	damaged[len(damaged)-1] ^= 0xFF
	if err := os.WriteFile(block, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRepository(ctx, local, id, repositoryTestPassword, VerifyOptions{}); errOn(err, "docs/sub/c.txt", errs.ErrCorrupted) != nil {
		t.Errorf("VerifyRepository(damaged block) %v", err)
	}
	if err := os.WriteFile(block, sealed, 0600); err != nil {
		t.Fatal(err)
	}

	forged := forgedCRCVersion(t, local, id, "docs/submarine.txt")
	if _, err := VerifyRepository(ctx, local, forged, repositoryTestPassword, VerifyOptions{}); errOn(err, "docs/submarine.txt", errs.ErrCorrupted) != nil {
		t.Errorf("VerifyRepository(forged CRC) %v", err)
	}

	if err := os.Remove(filepath.Join(dir, "blocks", string(repositoryBlockID(first["docs/a.txt"])))); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRepository(ctx, local, id, repositoryTestPassword, VerifyOptions{}); errOn(err, "docs/a.txt", errs.ErrCorrupted) != nil {
		t.Errorf("VerifyRepository(missing block) %v", err)
	}

	// 压缩过的块按解压后的原文核对
	dir, _, _ = twoVersionRepository(t, AlgorithmLZ77)
	if _, err := VerifyRepository(ctx, openedRepository(t, dir), repositoryVersionIDs(t, dir)[0], repositoryTestPassword, VerifyOptions{}); err != nil {
		t.Fatalf("VerifyRepository(lz77) error = %v", err)
	}
}
