package backup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFilteredScan(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"资料/空目录", "资料/node_modules", "其他"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"资料/笔记.txt": "abc", "资料/草稿.tmp": "draft",
		"资料/node_modules/依赖.txt": "module", "资料/图.bin": "binary", "其他/文件.txt": "other",
	} {
		writeFile(t, filepath.Join(root, name), content)
	}
	filter := Filter{IncludeDirs: []string{"资*"}, ExcludeDirs: []string{"node_*"}, IncludeFiles: []string{"*.txt"}, ExcludeFiles: []string{"*.tmp"}}
	selected, excluded, skips, err := ScanFiltered(root, filter)
	if err != nil || len(skips) != 0 {
		t.Fatalf("ScanFiltered() = %v, %v, want no errors", skips, err)
	}
	want := []string{"资料", "资料/空目录", "资料/笔记.txt"}
	slices.Sort(want)
	if got := paths(selected); !slices.Equal(got, want) {
		t.Fatalf("ScanFiltered() = %v, want %v", got, want)
	}
	if !slices.Contains(excluded, "资料/node_modules") || !slices.Contains(excluded, "资料/草稿.tmp") {
		t.Errorf("excluded = %v, want dependency directory and draft", excluded)
	}
	checkFilteredArchive(t, root, selected)
	checkScanWithoutRules(t, root)
}

func checkFilteredArchive(t *testing.T, root string, selected []Entry) {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "test.dbkp")
	if skips, err := Pack(context.Background(), archive, root, selected, PackOptions{}); err != nil || len(skips) != 0 {
		t.Fatalf("Pack() = %v, %v", skips, err)
	}
	records, err := Browse(archive, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(selected) {
		t.Fatalf("Browse() returned %d records, want %d", len(records), len(selected))
	}
	for i, record := range records {
		if record.Path != selected[i].Path {
			t.Errorf("record.Path = %q, want %q", record.Path, selected[i].Path)
		}
	}
}

func checkScanWithoutRules(t *testing.T, root string) {
	t.Helper()
	all, _, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	withoutRules, excluded, skips, err := ScanFiltered(root, Filter{})
	if err != nil || len(excluded) != 0 || len(skips) != 0 || !slices.Equal(paths(all), paths(withoutRules)) {
		t.Fatalf("ScanFiltered(no rules) = %v, %v, %v, %v", paths(withoutRules), excluded, skips, err)
	}
}

func TestFilterRejectsInvalidPattern(t *testing.T) {
	if _, _, _, err := ScanFiltered(t.TempDir(), Filter{ExcludeFiles: []string{"["}}); err == nil {
		t.Fatal("ScanFiltered(invalid pattern) = nil error")
	}
}

// Excluded 按目录、路径和文件名三种规则判断，文件在排除目录里也算排除
func TestFilterExcluded(t *testing.T) {
	f := Filter{ExcludeDirs: []string{"node_modules", "logs/old"}, ExcludeFiles: []string{"*.tmp"}, ExcludePaths: []string{"secret.txt"}}
	for _, tc := range []struct {
		name string
		dir  bool
		want bool
	}{
		{"node_modules", true, true},
		{"src/node_modules", true, true},
		{"src/node_modules/x.js", false, true},
		{"logs/old", true, true},
		{"logs/new", true, false},
		{"a/b.tmp", false, true},
		{"a/b.js", false, false},
		{"secret.txt", false, true},
		{"src/secret.txt", false, false},
		{"a/secret.txt", true, false},
	} {
		if got := f.Excluded(tc.name, tc.dir); got != tc.want {
			t.Errorf("Excluded(%q, %v) = %v, want %v", tc.name, tc.dir, got, tc.want)
		}
	}
}
