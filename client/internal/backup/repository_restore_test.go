package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"client/internal/repository"
)

// repositoryTree 是一个版本里各文件的内容，键是斜杠分隔的相对路径
type repositoryTree map[string][]byte

const repositoryTestPassword = "password"

// twoVersionRepository 连续备份两次，得到两份独立版本，返回仓库目录和两版的内容。
// 第二版改了样本首字节、删掉笔记、改了 docs/a.txt，其余不变；空目录两版都有。
// 两版靠内容区分，结果不随仓库是否复用数据块而变
func twoVersionRepository(t *testing.T, algo Algorithm) (dir string, first, second repositoryTree) {
	t.Helper()
	src := t.TempDir()
	sample := append(bytes.Repeat([]byte{'A'}, repositoryBlockSize), "tail-one"...)
	changed := bytes.Clone(sample)
	changed[0] = 'C'
	first = repositoryTree{
		"docs/a.txt":         []byte("a-one"),
		"docs/sub/c.txt":     []byte("c-one"),
		"docs/submarine.txt": []byte("near"),
		"样本.bin":             sample,
		"笔记.txt":             []byte("第一版笔记"),
	}
	second = repositoryTree{
		"docs/a.txt":         []byte("a-two"),
		"docs/sub/c.txt":     []byte("c-one"),
		"docs/submarine.txt": []byte("near"),
		"样本.bin":             changed,
	}
	if err := os.Mkdir(filepath.Join(src, "空目录"), 0700); err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	local, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, tree := range []repositoryTree{first, second} {
		writeTree(t, src, tree)
		if i == 1 {
			if err := os.Remove(filepath.Join(src, "笔记.txt")); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := BackupRepository(context.Background(), local, src, PackOptions{Algorithm: algo, Password: repositoryTestPassword}); err != nil {
			t.Fatalf("BackupRepository(version %d) error = %v", i+1, err)
		}
	}
	return dir, first, second
}

// writeTree 把 tree 写到 root 下，同名文件被覆盖
func writeTree(t *testing.T, root string, tree repositoryTree) {
	t.Helper()
	for name, data := range tree {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// openedRepository 重开 dir 里的仓库
func openedRepository(t *testing.T, dir string) *repository.Local {
	t.Helper()
	local, err := repository.OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	return local
}

// repositoryVersionIDs 按时间倒序返回 dir 里的版本 ID，[0] 是最新的一版
func repositoryVersionIDs(t *testing.T, dir string) []repository.VersionID {
	t.Helper()
	versions, err := openedRepository(t, dir).ListVersions(context.Background())
	if err != nil || len(versions) == 0 {
		t.Fatalf("ListVersions() = %v, %v, want at least one version", versions, err)
	}
	ids := make([]repository.VersionID, len(versions))
	for i, v := range versions {
		ids[i] = v.ID
	}
	return ids
}

// treePaths 返回 tree 里的文件路径，排序后便于比较
func treePaths(tree repositoryTree) []string {
	paths := make([]string, 0, len(tree))
	for name := range tree {
		paths = append(paths, name)
	}
	slices.Sort(paths)
	return paths
}

// treeTotals 数出 tree 里文件的个数和总字节数
func treeTotals(tree repositoryTree) (files int, size int64) {
	for _, data := range tree {
		files++
		size += int64(len(data))
	}
	return files, size
}

// checkRestoredTree 核对 dst 里恰好是 want 这些文件，内容逐字节一致；目录不在这里比
func checkRestoredTree(t *testing.T, dst string, want repositoryTree) {
	t.Helper()
	entries, skips, err := Scan(dst)
	if err != nil || len(skips) != 0 {
		t.Fatalf("Scan(%q) = %v, skips = %v", dst, err, skips)
	}
	var got []string
	for _, e := range entries {
		if e.Kind != KindFile {
			continue
		}
		got = append(got, e.Path)
		data, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(e.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, want[e.Path]) {
			t.Errorf("%s: content differs (%d bytes restored, want %d)", e.Path, len(data), len(want[e.Path]))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, treePaths(want)) {
		t.Errorf("restored files = %v, want %v", got, treePaths(want))
	}
}

// forgedCRCVersion 把 id 这一版清单里 name 的 CRC64 改掉，另存成一个新版本并返回它的 ID。
// 数据块都完好，只有清单里的校验值和原文对不上
func forgedCRCVersion(t *testing.T, local *repository.Local, id repository.VersionID, name string) repository.VersionID {
	t.Helper()
	ctx := context.Background()
	codec, err := local.Unlock(ctx, repositoryTestPassword, false)
	if err != nil {
		t.Fatal(err)
	}
	version, err := local.ReadVersion(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := codec.OpenManifest(version)
	if err != nil {
		t.Fatal(err)
	}
	var manifest repositoryManifest
	if err := json.Unmarshal(plain, &manifest); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(manifest.Records, func(r repositoryRecord) bool { return r.Path == name })
	if i < 0 {
		t.Fatalf("version %s has no record %q", id, name)
	}
	manifest.Records[i].CRC64 ^= 1
	forged := repository.Version{
		Info:     repository.VersionInfo{ID: "0123456789abcdef0123456789abcdef", CreatedAt: time.Now().UTC()},
		BlockIDs: version.BlockIDs,
	}
	if forged.Manifest, err = json.Marshal(manifest); err != nil {
		t.Fatal(err)
	}
	if forged.Manifest, err = codec.SealManifest(forged); err != nil {
		t.Fatal(err)
	}
	if err := local.CommitVersion(ctx, forged); err != nil {
		t.Fatal(err)
	}
	return forged.Info.ID
}

// 单个文件、子目录和整版都能还原，两版各还原各的；
// 进度先走完整版的校验，再走选中的那部分
func TestRepositoryRestoreOnlySelectedPaths(t *testing.T) {
	dir, first, second := twoVersionRepository(t, AlgorithmNone)
	ids := repositoryVersionIDs(t, dir)
	local := openedRepository(t, dir)
	tests := []struct {
		name    string
		version int // ids 的下标
		only    []string
		want    repositoryTree
	}{
		{name: "整版还原第二版", version: 0, want: second},
		{name: "整版还原第一版", version: 1, want: first},
		{name: "单个文件", version: 1, only: []string{"docs/sub/c.txt"}, want: repositoryTree{"docs/sub/c.txt": first["docs/sub/c.txt"]}},
		{name: "子目录带出全部子孙，不带同前缀的兄弟", version: 1, only: []string{"docs/sub"}, want: repositoryTree{"docs/sub/c.txt": first["docs/sub/c.txt"]}},
		{name: "第一版才有的笔记", version: 1, only: []string{"笔记.txt"}, want: repositoryTree{"笔记.txt": first["笔记.txt"]}},
		{name: "版本里没有的路径", version: 1, only: []string{"missing"}, want: repositoryTree{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var verified, restored Progress
			opts := RepositoryRestoreOptions{
				Password: repositoryTestPassword,
				Only:     tc.only,
				Progress: func(p Progress) {
					if p.Phase == PhaseVerifying {
						verified = p
						return
					}
					restored = p
				},
			}
			dst := filepath.Join(t.TempDir(), "missing", "restore")
			result, err := RestoreRepository(context.Background(), local, ids[tc.version], dst, opts)
			if err != nil {
				t.Fatalf("RestoreRepository(only %v) error = %v", tc.only, err)
			}
			checkRestoredTree(t, dst, tc.want)
			if tc.only == nil {
				if info, err := os.Stat(filepath.Join(dst, "空目录")); err != nil || !info.IsDir() {
					t.Errorf("空目录 was not restored: %v", err)
				}
			}
			files, size := treeTotals(tc.want)
			if result.Restored != files || result.Bytes != size || result.Skipped != 0 || result.Renamed != 0 || len(result.Unsupported) != 0 {
				t.Errorf("RestoreRepository(only %v) = %+v; want %d files, %d bytes, nothing skipped or renamed", tc.only, result, files, size)
			}
			whole := first
			if tc.version == 0 {
				whole = second
			}
			wholeFiles, wholeSize := treeTotals(whole)
			if verified.Phase != PhaseVerifying || verified.DoneFiles != wholeFiles || verified.TotalFiles != wholeFiles || verified.DoneBytes != wholeSize || verified.TotalBytes != wholeSize {
				t.Errorf("last verifying progress = %+v; want the whole version, %d files, %d bytes", verified, wholeFiles, wholeSize)
			}
			if restored.Phase != PhaseRestoring || restored.DoneFiles != files || restored.TotalFiles != files || restored.DoneBytes != size || restored.TotalBytes != size {
				t.Errorf("last restoring progress = %+v; want %d files, %d bytes", restored, files, size)
			}
		})
	}
}
