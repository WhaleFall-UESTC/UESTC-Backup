package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"client/internal/errs"
)

func TestInspectPlainArchive(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello")
	entries := scanOK(t, root)

	for _, algo := range []Algorithm{AlgorithmNone, AlgorithmHuffman, AlgorithmLZ77} {
		t.Run(fmt.Sprintf("algorithm %d", algo), func(t *testing.T) {
			archive := packTreeAlgo(t, root, entries, algo)
			info, err := Inspect(archive)
			if err != nil {
				t.Fatalf("Inspect(%q) error = %v", archive, err)
			}
			if info.Encrypted {
				t.Error("Inspect() Encrypted = true, want false")
			}
			stat, err := os.Stat(archive)
			if err != nil {
				t.Fatalf("Setup failed: stat the archive: %v", err)
			}
			if info.Size != stat.Size() {
				t.Errorf("Inspect() Size = %d, want %d", info.Size, stat.Size())
			}
		})
	}
}

func TestInspectEncryptedArchive(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello")
	archive := packTreeEnc(t, root, scanOK(t, root), AlgorithmLZ77, "pw")

	info, err := Inspect(archive)
	if err != nil {
		t.Fatalf("Inspect(%q) error = %v", archive, err)
	}
	if !info.Encrypted {
		t.Error("Inspect() Encrypted = false, want true")
	}
	stat, err := os.Stat(archive)
	if err != nil {
		t.Fatalf("Setup failed: stat the archive: %v", err)
	}
	if info.Size != stat.Size() {
		t.Errorf("Inspect() Size = %d, want %d", info.Size, stat.Size())
	}
}

func TestInspectReadsOnlyPublicHeader(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello")
	archive := packTreeEnc(t, root, scanOK(t, root), AlgorithmLZ77, "pw")
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("Setup failed: read the archive: %v", err)
	}
	headerOnly := filepath.Join(t.TempDir(), "header-only.dbkp")
	if err := os.WriteFile(headerOnly, raw[:layoutHeaderSize], 0o644); err != nil {
		t.Fatalf("Setup failed: write the header-only archive: %v", err)
	}

	info, err := Inspect(headerOnly)
	if err != nil {
		t.Fatalf("Inspect(%q) error = %v", headerOnly, err)
	}
	if !info.Encrypted {
		t.Error("Inspect() Encrypted = false, want true")
	}
	if info.Size != layoutHeaderSize {
		t.Errorf("Inspect() Size = %d, want %d", info.Size, layoutHeaderSize)
	}
}

func TestInspectRejectsNonArchive(t *testing.T) {
	for _, content := range []string{"", "this is not an archive\n"} {
		t.Run(fmt.Sprintf("content %q", content), func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "x.dbkp")
			writeFile(t, archive, content)

			_, err := Inspect(archive)
			if problem := errOn(err, archive, errs.ErrNotArchive); problem != nil {
				t.Errorf("Inspect(%q): %v", archive, problem)
			}
		})
	}
}

func TestInspectMissingArchive(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "missing.dbkp")
	_, err := Inspect(archive)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Inspect(%q) error = %v, want errors.Is(err, fs.ErrNotExist)", archive, err)
	}
}

func TestBrowseMatchesPackedEntries(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello")
	writeFile(t, filepath.Join(root, "dir", "b.txt"), "world")
	entries := scanOK(t, root)
	plain := packTree(t, root, entries)
	encrypted := packTreeEnc(t, root, entries, AlgorithmLZ77, "pw")

	tests := []struct {
		name     string
		archive  string
		password string
	}{
		{name: "明文", archive: plain},
		{name: "加密", archive: encrypted, password: "pw"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			records, err := Browse(tc.archive, tc.password)
			if err != nil {
				t.Fatalf("Browse(%q) error = %v", tc.archive, err)
			}
			if diff := diffRecords(records, entries); diff != nil {
				t.Errorf("Browse() %v", diff)
			}
		})
	}
}

func TestBrowseRejectsWrongPassword(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello")
	archive := packTreeEnc(t, root, scanOK(t, root), AlgorithmNone, "right")

	if _, err := Browse(archive, "wrong"); !errors.Is(err, errs.ErrWrongPassword) {
		t.Errorf("Browse() error = %v, want errors.Is(err, errs.ErrWrongPassword)", err)
	}
}

func TestBrowseLargeArchive(t *testing.T) {
	const count = 10_000
	raw := packBytes(t, t.TempDir(), nil)
	for i := 0; i < count; i++ {
		raw = append(raw, forgedRecord(fmt.Sprintf("file/%05d", i), byte(KindFile))...)
	}
	archive := filepath.Join(t.TempDir(), "large.dbkp")
	if err := os.WriteFile(archive, raw, 0o644); err != nil {
		t.Fatalf("Setup failed: write the archive: %v", err)
	}

	start := time.Now()
	records, err := Browse(archive, "")
	if err != nil {
		t.Fatalf("Browse(%q) error = %v", archive, err)
	}
	if len(records) != count {
		t.Fatalf("Browse() returned %d records, want %d", len(records), count)
	}
	if records[0].Path != "file/00000" || records[count-1].Path != "file/09999" {
		t.Errorf("Browse() changed record order: first = %q, last = %q", records[0].Path, records[count-1].Path)
	}
	t.Logf("Browse() read %d records in %v", len(records), time.Since(start))
}
