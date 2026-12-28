package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCombinedFilterBoundaries(t *testing.T) {
	root := t.TempDir()
	start := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	cases := []struct {
		name string
		size int
		mod  time.Time
	}{
		{"资料/项目/min.txt", 3, start},
		{"资料/项目/max.txt", 5, end},
		{"资料/项目/small.txt", 2, start},
		{"资料/项目/large.txt", 6, end},
		{"资料/项目/early.txt", 4, start.Add(-time.Second)},
		{"资料/项目/late.txt", 4, end.Add(time.Second)},
		{"资料/项目/排除.txt", 4, start},
		{"资料/项目/skip.tmp", 4, start},
		{"资料/项目/node_modules/dep.txt", 4, start},
		{"资料/其他/min.txt", 3, start},
		{"其他/项目/min.txt", 3, start},
	}
	for _, c := range cases {
		p := filepath.Join(root, c.name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, p, strings.Repeat("x", c.size))
		if err := os.Chtimes(p, c.mod, c.mod); err != nil {
			t.Fatal(err)
		}
	}
	filter := Filter{
		IncludePaths: []string{"资料/项目"}, ExcludePaths: []string{"资料/项目/排除.txt"},
		IncludeDirs: []string{"资料"}, ExcludeDirs: []string{"node_modules"},
		IncludeFiles: []string{"*.txt"}, MinBytes: new(int64(3)), MaxBytes: new(int64(5)),
		ModifiedFrom: start.Format(time.RFC3339), ModifiedTo: end.Format(time.RFC3339),
	}
	selected, excluded, skips, err := ScanFiltered(root, filter)
	if err != nil || len(skips) != 0 {
		t.Fatalf("scan: %v, %v", err, skips)
	}
	want := []string{"资料", "资料/项目", "资料/项目/max.txt", "资料/项目/min.txt"}
	if !slices.Equal(paths(selected), want) {
		t.Fatalf("paths = %v, want %v", paths(selected), want)
	}
	for _, name := range []string{"资料/项目/排除.txt", "资料/项目/small.txt", "资料/项目/late.txt"} {
		if !slices.Contains(excluded, name) {
			t.Errorf("missing exclusion %s: %v", name, excluded)
		}
	}
	checkFilteredArchive(t, root, selected)
}

func TestCombinedFilterInvalidRanges(t *testing.T) {
	for _, f := range []Filter{
		{MinBytes: new(int64(-1))},
		{MaxBytes: new(int64(-1))},
		{MinBytes: new(int64(6)), MaxBytes: new(int64(5))},
		{ModifiedFrom: "bad"},
		{ModifiedTo: "bad"},
		{ModifiedFrom: "2026-12-25T00:00:00Z", ModifiedTo: "2026-12-24T00:00:00Z"},
		{IncludePaths: []string{"../outside"}},
		{IncludePaths: []string{"C:/outside"}},
		{ExcludePaths: []string{"[invalid"}},
	} {
		if err := f.Validate(); err == nil {
			t.Errorf("accepted invalid rule %+v", f)
		}
	}
}
