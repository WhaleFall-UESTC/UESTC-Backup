package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"client/internal/errs"
)

func TestRepositoryRestoreConflictPolicies(t *testing.T) {
	dir, _, second := twoVersionRepository(t, AlgorithmNone)
	id := repositoryVersionIDs(t, dir)[0]
	local := openedRepository(t, dir)
	files, _ := treeTotals(second)
	tests := []struct {
		name         string
		conflict     Conflict
		wantErr      error
		wantA        string // docs/a.txt 最后的内容
		wantCopied   string // docs/a.1.txt 的内容，空串表示没有这个文件
		wantNames    []string
		wantRestored int
		wantSkipped  int
		wantRenamed  int
	}{
		{name: "目标非空就停", conflict: ConflictFail, wantErr: errs.ErrTargetNotEmpty, wantA: "old", wantNames: []string{"docs", "keep.txt"}},
		{name: "覆盖", conflict: ConflictOverwrite, wantA: "a-two", wantNames: []string{"docs", "keep.txt", "样本.bin", "空目录"}, wantRestored: files},
		{name: "跳过", conflict: ConflictSkip, wantA: "old", wantNames: []string{"docs", "keep.txt", "样本.bin", "空目录"}, wantRestored: files - 1, wantSkipped: 1},
		{name: "改名另存", conflict: ConflictRename, wantA: "old", wantCopied: "a-two", wantNames: []string{"docs", "keep.txt", "样本.bin", "空目录"}, wantRestored: files, wantRenamed: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := t.TempDir()
			writeTree(t, dst, repositoryTree{"docs/a.txt": []byte("old"), "keep.txt": []byte("keep")})
			opts := RepositoryRestoreOptions{Password: repositoryTestPassword, Conflict: tc.conflict}
			result, err := RestoreRepository(context.Background(), local, id, dst, opts)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("RestoreRepository() error = %v, want errors.Is(err, %v)", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("RestoreRepository() error = %v", err)
			}
			if got := readFile(t, filepath.Join(dst, "docs", "a.txt")); got != tc.wantA {
				t.Errorf("docs/a.txt = %q, want %q", got, tc.wantA)
			}
			if tc.wantCopied != "" {
				if got := readFile(t, filepath.Join(dst, "docs", "a.1.txt")); got != tc.wantCopied {
					t.Errorf("docs/a.1.txt = %q, want %q", got, tc.wantCopied)
				}
			}
			if got := entryNames(t, dst); !slices.Equal(got, tc.wantNames) {
				t.Errorf("the target holds %v, want %v", got, tc.wantNames)
			}
			if tc.wantErr == nil && (result.Restored != tc.wantRestored || result.Skipped != tc.wantSkipped || result.Renamed != tc.wantRenamed) {
				t.Errorf("RestoreRepository() = %+v; want %d restored, %d skipped, %d renamed", result, tc.wantRestored, tc.wantSkipped, tc.wantRenamed)
			}
		})
	}
}

// occupiedModTime 是目标里原有文件的修改时间，还原出错或取消后它不该变
var occupiedModTime = time.Date(2020, 5, 4, 3, 2, 1, 0, time.UTC)

// occupiedTarget 造一个已有 docs/a.txt 和 keep.txt 的目标目录
func occupiedTarget(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	writeTree(t, dst, repositoryTree{"docs/a.txt": []byte("old"), "keep.txt": []byte("keep")})
	if err := os.Chtimes(filepath.Join(dst, "docs", "a.txt"), occupiedModTime, occupiedModTime); err != nil {
		t.Fatal(err)
	}
	return dst
}

// checkOccupiedTarget 核对目标目录和还原之前一模一样
func checkOccupiedTarget(t *testing.T, dst string) {
	t.Helper()
	if got := entryNames(t, dst); !slices.Equal(got, []string{"docs", "keep.txt"}) {
		t.Errorf("the target holds %v, want docs and keep.txt only", got)
	}
	target := filepath.Join(dst, "docs", "a.txt")
	if got := readFile(t, target); got != "old" {
		t.Errorf("docs/a.txt = %q, want the old content", got)
	}
	if info, err := os.Stat(target); err != nil {
		t.Fatal(err)
	} else if !info.ModTime().Equal(occupiedModTime) {
		t.Errorf("docs/a.txt: ModTime = %v, want it untouched %v", info.ModTime(), occupiedModTime)
	}
}

// 出错或取消时目标里原有的文件不动，也不留写了一半的文件。
// 只还原一个文件时同样先校验整版，别的文件坏了就什么都不写
func TestRepositoryRestoreFailuresKeepTarget(t *testing.T) {
	dir, _, second := twoVersionRepository(t, AlgorithmNone)
	ids := repositoryVersionIDs(t, dir)
	local := openedRepository(t, dir)
	overwrite := RepositoryRestoreOptions{Password: repositoryTestPassword, Conflict: ConflictOverwrite}
	forged := forgedCRCVersion(t, local, ids[0], "样本.bin")

	t.Run("清单里的校验值不对", func(t *testing.T) {
		dst := occupiedTarget(t)
		if _, err := RestoreRepository(context.Background(), local, forged, dst, overwrite); errOn(err, "样本.bin", errs.ErrCorrupted) != nil {
			t.Errorf("RestoreRepository(forged CRC) %v", err)
		}
		checkOccupiedTarget(t, dst)
	})

	// docs/a.txt 按路径排在最前面，是第一个还原的文件
	t.Run("覆盖之后取消", func(t *testing.T) {
		dst := occupiedTarget(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		opts := overwrite
		opts.Progress = func(p Progress) {
			if p.Phase == PhaseRestoring && p.DoneFiles == 1 {
				cancel()
			}
		}
		if _, err := RestoreRepository(ctx, local, ids[0], dst, opts); !errors.Is(err, context.Canceled) {
			t.Fatalf("RestoreRepository(cancelled) error = %v, want Canceled", err)
		}
		if got := entryNames(t, dst); !slices.Equal(got, []string{"docs", "keep.txt"}) {
			t.Errorf("the target holds %v, want docs and keep.txt only", got)
		}
		if got := readFile(t, filepath.Join(dst, "docs", "a.txt")); got != "a-two" {
			t.Errorf("docs/a.txt = %q, want the content restored before cancelling", got)
		}
	})

	if err := os.Remove(filepath.Join(dir, "blocks", string(repositoryBlockID(second["docs/submarine.txt"])))); err != nil {
		t.Fatal(err)
	}
	t.Run("缺块", func(t *testing.T) {
		dst := occupiedTarget(t)
		if _, err := RestoreRepository(context.Background(), local, ids[0], dst, overwrite); errOn(err, "docs/submarine.txt", errs.ErrCorrupted) != nil {
			t.Errorf("RestoreRepository(missing block) %v", err)
		}
		checkOccupiedTarget(t, dst)
	})

	t.Run("只选完好的文件，别的文件缺块", func(t *testing.T) {
		dst := t.TempDir()
		opts := RepositoryRestoreOptions{Password: repositoryTestPassword, Only: []string{"docs/a.txt"}}
		if _, err := RestoreRepository(context.Background(), local, ids[0], dst, opts); errOn(err, "docs/submarine.txt", errs.ErrCorrupted) != nil {
			t.Errorf("RestoreRepository(only docs/a.txt, missing block elsewhere) %v", err)
		}
		if got := entryNames(t, dst); len(got) != 0 {
			t.Errorf("the target holds %v, want nothing", got)
		}
	})

	t.Run("未知的冲突策略", func(t *testing.T) {
		opts := RepositoryRestoreOptions{Password: repositoryTestPassword, Conflict: Conflict(99)}
		if _, err := RestoreRepository(context.Background(), local, ids[0], t.TempDir(), opts); !errors.Is(err, errs.ErrInvalidArgument) {
			t.Fatalf("RestoreRepository(conflict 99) error = %v, want InvalidArgument", err)
		}
	})
}

func TestRepositoryRestoreProtectsRepositoryInTarget(t *testing.T) {
	dir, _, _ := twoVersionRepository(t, AlgorithmNone)
	id := repositoryVersionIDs(t, dir)[0]
	dst := t.TempDir()
	protected := filepath.Join(dst, "docs")
	if err := os.Rename(dir, protected); err != nil {
		t.Fatal(err)
	}
	local := openedRepository(t, protected)
	opts := RepositoryRestoreOptions{Password: repositoryTestPassword, Conflict: ConflictOverwrite, Only: []string{"docs/a.txt"}}
	_, err := RestoreRepository(context.Background(), local, id, dst, opts)
	if !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("RestoreRepository() error = %v, want InvalidArgument", err)
	}
	if _, err := os.Stat(filepath.Join(protected, "a.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("restored file in repository: stat error = %v, want absent file", err)
	}
}
