package manager

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/tasks"
)

// TestIssue66LegacyArchiveRoundTrip keeps the old single-file task path covered
// while exercising every archive representation used in the demonstration.
func TestIssue66LegacyArchiveRoundTrip(t *testing.T) {
	algorithms := []struct {
		name string
		algo backup.Algorithm
		text string
	}{
		{name: "none", algo: backup.AlgorithmNone, text: "plain archive"},
		{name: "huffman", algo: backup.AlgorithmHuffman, text: "huffman archive " + strings.Repeat("repeat ", 80)},
		{name: "lz77", algo: backup.AlgorithmLZ77, text: "lz77 archive " + strings.Repeat("repeat ", 80)},
	}

	for _, tc := range algorithms {
		t.Run(tc.name, func(t *testing.T) {
			useTempConfig(t)
			src := t.TempDir()
			writeIssue66Fixture(t, src, tc.text)
			archive := filepath.Join(t.TempDir(), tc.name+".dbkp")
			entries, skips, err := backup.Scan(src)
			if err != nil || len(skips) != 0 {
				t.Fatalf("Scan() = %d entries, skips %v, error %v", len(entries), skips, err)
			}
			if _, err := backup.Pack(context.Background(), archive, src, entries, backup.PackOptions{Algorithm: tc.algo}); err != nil {
				t.Fatalf("Pack() old archive: %v", err)
			}
			writeLegacyTask(t, "legacy-"+tc.name, src, archive, tc.algo, false)

			list, err := ListTasks()
			if err != nil || len(list) != 1 || list[0].TargetKind != tasks.TargetArchive {
				t.Fatalf("legacy task = %+v, error %v, want archive target", list, err)
			}
			before, err := backup.Browse(archive, "")
			if err != nil {
				t.Fatalf("Browse(old archive) = %v", err)
			}

			id, err := StartBackup(list[0].Name, "")
			if err != nil {
				t.Fatalf("StartBackup(overwrite) = %v", err)
			}
			state := waitState(t, id)
			if state.State != StateDone || state.Result == nil || state.Result.Files != 3 {
				t.Fatalf("overwrite state = %+v, want done with three files", state)
			}
			after, err := backup.Browse(archive, "")
			if err != nil {
				t.Fatalf("Browse(new archive) = %v", err)
			}
			if !sameIssue66Records(after, before) {
				t.Fatalf("legacy archive records changed after overwrite\nbefore: %+v\nafter:  %+v", before, after)
			}

			dst := t.TempDir()
			restoreID, err := StartRestore(archive, dst, "", backup.ConflictFail, nil)
			if err != nil {
				t.Fatalf("StartRestore() = %v", err)
			}
			restored := waitState(t, restoreID)
			if restored.State != StateDone || restored.Result == nil || restored.Result.Files != 3 {
				t.Fatalf("restore state = %+v, want done with three files", restored)
			}
			assertIssue66Fixture(t, src, dst)
		})
	}
}

func sameIssue66Records(a, b []backup.Record) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Path != b[i].Path || a[i].Kind != b[i].Kind || a[i].Size != b[i].Size || a[i].CRC64 != b[i].CRC64 {
			return false
		}
	}
	return true
}

func TestIssue66EncryptedArchiveProtectsTargetOnFailure(t *testing.T) {
	useTempConfig(t)
	src := t.TempDir()
	writeIssue66Fixture(t, src, "encrypted archive")
	archive := filepath.Join(t.TempDir(), "encrypted.dbkp")
	entries, _, err := backup.Scan(src)
	if err != nil {
		t.Fatal(err)
	}
	const password = "issue-66-password"
	if _, err := backup.Pack(context.Background(), archive, src, entries, backup.PackOptions{Algorithm: backup.AlgorithmLZ77, Password: password}); err != nil {
		t.Fatalf("Pack(encrypted) = %v", err)
	}
	writeLegacyTask(t, "encrypted", src, archive, backup.AlgorithmLZ77, true)

	dst := t.TempDir()
	marker := filepath.Join(dst, "keep.txt")
	if err := os.WriteFile(marker, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := StartRestore(archive, dst, "wrong", backup.ConflictOverwrite, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := waitState(t, id)
	if state.State != StateFailed || state.Result == nil || state.Result.Code != int(errs.WrongPassword) {
		t.Fatalf("wrong password state = %+v, want WrongPassword failure", state)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "original" {
		t.Fatalf("target marker after wrong password = %q, %v", got, err)
	}

	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 0xff
	corrupt := filepath.Join(t.TempDir(), "corrupt.dbkp")
	if err := os.WriteFile(corrupt, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	id, err = StartRestore(corrupt, dst, password, backup.ConflictOverwrite, nil)
	if err != nil {
		t.Fatal(err)
	}
	state = waitState(t, id)
	if state.State != StateFailed || state.Result == nil || state.Result.Code != int(errs.Corrupted) {
		t.Fatalf("corrupt archive state = %+v, want Corrupted failure", state)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "original" {
		t.Fatalf("target marker after corrupt archive = %q, %v", got, err)
	}
}

func TestIssue66FilterPreviewMatchesArchive(t *testing.T) {
	useTempConfig(t)
	src := t.TempDir()
	writeIssue66Fixture(t, src, "filtered archive")
	filter := backup.Filter{ExcludeFiles: []string{"*.tmp"}}
	preview, err := PreviewBackup(src, filter)
	if err != nil {
		t.Fatalf("PreviewBackup() = %v", err)
	}
	archive := filepath.Join(t.TempDir(), "filtered.dbkp")
	task := tasks.Task{Name: "filtered", Source: src, Destination: archive, Algorithm: "none", Filter: &filter}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	id, err := StartBackup(task.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	state := waitState(t, id)
	if state.State != StateDone {
		t.Fatalf("filtered backup state = %+v", state)
	}
	records, err := backup.Browse(archive, "")
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(records))
	for _, record := range records {
		paths = append(paths, record.Path)
	}
	if !reflect.DeepEqual(paths, preview.Paths) {
		t.Fatalf("archive paths = %v, preview paths = %v", paths, preview.Paths)
	}
}

func writeIssue66Fixture(t *testing.T, root, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "docs", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		"docs/notes.txt":        text,
		"docs/nested/readme.md": "nested content",
		"draft.tmp":             "excluded draft",
	} {
		name := filepath.Join(root, filepath.FromSlash(path))
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeLegacyTask(t *testing.T, name, source, archive string, algorithm backup.Algorithm, encrypted bool) {
	t.Helper()
	path, err := TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal([]map[string]any{{
		"id": name, "name": name, "source": source, "destination": archive,
		"algorithm": algorithmName(algorithm), "encrypted": encrypted,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
}

func algorithmName(algo backup.Algorithm) string {
	switch algo {
	case backup.AlgorithmHuffman:
		return "huffman"
	case backup.AlgorithmLZ77:
		return "lz77"
	default:
		return "none"
	}
}

func assertIssue66Fixture(t *testing.T, source, restored string) {
	t.Helper()
	for _, path := range []string{"docs/notes.txt", "docs/nested/readme.md", "draft.tmp"} {
		want, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(restored, filepath.FromSlash(path)))
		if err != nil || string(got) != string(want) {
			t.Fatalf("restored %s = %q, %v, want %q", path, got, err, want)
		}
	}
}
