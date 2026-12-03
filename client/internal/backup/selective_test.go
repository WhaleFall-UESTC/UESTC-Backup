package backup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"client/internal/errs"
)

func TestUnpackOnlyRestoresSelectedPaths(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "a")
	writeFile(t, filepath.Join(root, "docs", "b.txt"), "b")
	writeFile(t, filepath.Join(root, "docs", "sub", "c.txt"), "c")
	writeFile(t, filepath.Join(root, "docs", "sub", "deep", "d.txt"), "d")
	writeFile(t, filepath.Join(root, "docs", "submarine.txt"), "not under docs/sub")
	writeFile(t, filepath.Join(root, "other", "e.txt"), "e")
	archive := packTree(t, root, scanOK(t, root))

	tests := []struct {
		name         string
		only         []string
		wantPaths    []string
		wantRestored int
		wantBytes    int64
		wantFile     string
		wantContent  string
	}{
		{
			name: "深层文件按需建出上级目录",
			only: []string{"docs/sub/deep/d.txt"},
			wantPaths: []string{
				"docs", "docs/sub", "docs/sub/deep", "docs/sub/deep/d.txt",
			},
			wantRestored: 1,
			wantBytes:    1,
			wantFile:     "docs/sub/deep/d.txt",
			wantContent:  "d",
		},
		{
			name: "子目录包含全部子孙但不包含同名前缀",
			only: []string{"docs/sub"},
			wantPaths: []string{
				"docs", "docs/sub", "docs/sub/c.txt", "docs/sub/deep", "docs/sub/deep/d.txt",
			},
			wantRestored: 2,
			wantBytes:    2,
			wantFile:     "docs/sub/c.txt",
			wantContent:  "c",
		},
		{
			name:         "归档里没有的路径不还原任何记录",
			only:         []string{"missing"},
			wantPaths:    []string{},
			wantRestored: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := t.TempDir()
			result, err := Unpack(context.Background(), archive, dst, "", UnpackOptions{Only: tc.only})
			if err != nil {
				t.Fatalf("Unpack() error = %v", err)
			}
			if result.Restored != tc.wantRestored || result.Bytes != tc.wantBytes || result.Skipped != 0 || result.Renamed != 0 {
				t.Errorf("Unpack() result = %+v, want %d restored, %d bytes, no skips or renames", result, tc.wantRestored, tc.wantBytes)
			}
			if len(result.Unsupported) != 0 {
				t.Errorf("Unsupported = %v, want none", result.Unsupported)
			}
			entries, skips, err := Scan(dst)
			if err != nil || len(skips) != 0 {
				t.Fatalf("Scan(%q) = %v, skips = %v", dst, err, skips)
			}
			if got := paths(entries); !slices.Equal(got, tc.wantPaths) {
				t.Errorf("restored paths = %v, want %v", got, tc.wantPaths)
			}
			if tc.wantFile != "" {
				if got := readFile(t, filepath.Join(dst, filepath.FromSlash(tc.wantFile))); got != tc.wantContent {
					t.Errorf("%s = %q, want %q", tc.wantFile, got, tc.wantContent)
				}
			}
		})
	}
}

func TestUnpackOnlyStillVerifiesUnselectedData(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "good.txt"), "good")
	writeFile(t, filepath.Join(src, "bad.txt"), "bad")
	raw := packBytes(t, src, []Entry{
		{Path: "good.txt", Kind: KindFile, Size: 4},
		{Path: "bad.txt", Kind: KindFile, Size: 3},
	})
	badData := int64(layoutHeaderSize+layoutRecordHeaderSize+len("good.txt")) + layoutPaddedSize(4) +
		int64(layoutRecordHeaderSize+len("bad.txt"))
	raw[badData] ^= 0xFF
	archive := filepath.Join(t.TempDir(), "damaged.dbkp")
	if err := os.WriteFile(archive, raw, 0o644); err != nil {
		t.Fatalf("Setup failed: write the damaged archive: %v", err)
	}

	dst := t.TempDir()
	_, err := Unpack(context.Background(), archive, dst, "", UnpackOptions{Only: []string{"good.txt"}})
	if problem := errOn(err, "bad.txt", errs.ErrCorrupted); problem != nil {
		t.Errorf("Unpack() %v", problem)
	}
	if got := entryNames(t, dst); len(got) != 0 {
		t.Errorf("Unpack() left %v in the target, want nothing", got)
	}
}

func TestUnpackOnlyReportsSelectedUnsupported(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "a.txt"), "hello")
	archive := packTree(t, src, []Entry{
		{Path: "link", Kind: KindSymlink, Size: 5},
		{Path: "a.txt", Kind: KindFile, Size: 5},
	})

	tests := []struct {
		name            string
		only            []string
		wantFiles       int
		wantUnsupported []string
	}{
		{name: "未选中的符号链接不报", only: []string{"a.txt"}, wantFiles: 1},
		{name: "选中的符号链接单列", only: []string{"link"}, wantUnsupported: []string{"link"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := t.TempDir()
			result, err := Unpack(context.Background(), archive, dst, "", UnpackOptions{Only: tc.only})
			if err != nil {
				t.Fatalf("Unpack() error = %v", err)
			}
			if result.Restored != tc.wantFiles {
				t.Errorf("Restored = %d, want %d", result.Restored, tc.wantFiles)
			}
			if !slices.Equal(result.Unsupported, tc.wantUnsupported) {
				t.Errorf("Unsupported = %v, want %v", result.Unsupported, tc.wantUnsupported)
			}
		})
	}
}
