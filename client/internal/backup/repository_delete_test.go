package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"client/internal/errs"
	"client/internal/repository"
)

func TestDeleteRepositoryVersion(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		name := "shared blocks"
		if damaged {
			name = "unknown references"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			local, first, second, sample := deletionFixture(t)
			other, err := repository.OpenLocal(local.Path())
			if err != nil {
				t.Fatal(err)
			}
			restoreDeletionSample(t, other, first.ID, strings.Repeat("a", repositoryBlockSize)+"tail", true)
			restoreDeletionSample(t, other, second.ID, sample, false)
			version, err := local.ReadVersion(ctx, second.ID)
			if err != nil {
				t.Fatal(err)
			}
			var saved []byte
			record := filepath.Join(local.Path(), "versions", string(second.ID)+".json")
			if damaged {
				saved, err = os.ReadFile(record)
				if err != nil {
					t.Fatal(err)
				}
				altered := strings.Replace(string(saved), string(version.BlockIDs[0]), strings.Repeat("0", 64), 1)
				if err := os.WriteFile(record, []byte(altered), 0600); err != nil {
					t.Fatal(err)
				}
			}
			result, err := DeleteRepositoryVersion(ctx, other, first.ID, "password")
			if err != nil || result.ID != first.ID || (result.Warning != "") != damaged {
				t.Fatalf("DeleteRepositoryVersion = %+v, %v", result, err)
			}
			if _, err := local.ReadVersion(ctx, first.ID); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("ReadVersion(deleted) = %v, want missing", err)
			}
			assertDeletionBlocks(t, local, !damaged, "note", strings.Repeat("a", repositoryBlockSize))
			assertDeletionBlocks(t, local, false, "tail", "orphan", strings.Repeat("b", repositoryBlockSize))
			if damaged {
				if err := os.WriteFile(record, saved, 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := repository.OpenLocal(local.Path())
			if err != nil {
				t.Fatal(err)
			}
			versions, err := reopened.ListVersions(ctx)
			if err != nil || len(versions) != 1 || versions[0].ID != second.ID {
				t.Fatalf("ListVersions = %v, %v, want only %s", versions, err, second.ID)
			}
			restoreDeletionSample(t, reopened, second.ID, sample, false)
			if _, err := DeleteRepositoryVersion(ctx, reopened, first.ID, "password"); err == nil {
				t.Fatal("DeleteRepositoryVersion(repeated) succeeded")
			}
			if _, err := DeleteRepositoryVersion(ctx, reopened, second.ID, "password"); err != nil {
				t.Fatal(err)
			}
			versions, err = reopened.ListVersions(ctx)
			if err != nil || len(versions) != 0 {
				t.Fatalf("ListVersions = %v, %v, want empty", versions, err)
			}
		})
	}
}

func TestDeleteRepositoryVersionCleanupInterrupted(t *testing.T) {
	ctx := context.Background()
	local, first, second, sample := deletionFixture(t)
	// 挡住首个回收候选，验证后续候选仍然保留
	old := repositoryBlockID([]byte(strings.Repeat("a", repositoryBlockSize)))
	note := repositoryBlockID([]byte("note"))
	bad, later := min(old, note), max(old, note)
	path := filepath.Join(local.Path(), "blocks", string(bad))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	result, err := DeleteRepositoryVersion(ctx, local, first.ID, "password")
	if err != nil || result.ID != first.ID || result.Warning == "" {
		t.Fatalf("DeleteRepositoryVersion = %+v, %v, want deleted with warning", result, err)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("Stat(abnormal candidate) = %v, %v, want directory", info, err)
	}
	if _, err := os.Stat(filepath.Join(local.Path(), "blocks", string(later))); err != nil {
		t.Fatal(err)
	}
	reopened, err := repository.OpenLocal(local.Path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadVersion(ctx, first.ID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadVersion(deleted) = %v, want missing", err)
	}
	restoreDeletionSample(t, reopened, second.ID, sample, false)
}

func TestDeleteRepositoryVersionRejected(t *testing.T) {
	local, first, _, _ := deletionFixture(t)
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := DeleteRepositoryVersion(cancelled, local, first.ID, "password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteRepositoryVersion(cancelled) = %v", err)
	}
	for _, id := range []repository.VersionID{"", "../outside", repository.VersionID(strings.Repeat("0", 32)), first.ID} {
		pw := "password"
		if id == first.ID {
			pw = "wrong"
		}
		if _, err := DeleteRepositoryVersion(ctx, local, id, pw); err == nil {
			t.Fatalf("DeleteRepositoryVersion(%q) succeeded", id)
		}
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions = %v, %v, want two versions", versions, err)
	}
	assertDeletionBlocks(t, local, false, "note", "tail")
}

func TestDeleteRepositoryVersionDuringBackup(t *testing.T) {
	local, first, second, sample := deletionFixture(t)
	other, err := repository.OpenLocal(local.Path())
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "sample"), strings.Repeat("a", repositoryBlockSize)+"tail")
	ctx := context.Background()
	checked := false
	opts := PackOptions{Password: "password", Progress: func(p Progress) {
		if p.DoneFiles == 0 || checked {
			return
		}
		checked = true
		if _, err := DeleteRepositoryVersion(ctx, other, first.ID, "password"); !errors.Is(err, errs.ErrJobBusy) {
			t.Errorf("DeleteRepositoryVersion(during backup) = %v, want JobBusy", err)
		}
	}}
	if _, err := BackupRepository(ctx, local, src, opts); err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("backup never reached pre-commit progress")
	}
	if _, err := DeleteRepositoryVersion(ctx, other, first.ID, "password"); err != nil {
		t.Fatal(err)
	}
	assertDeletionBlocks(t, local, true, "note")
	assertDeletionBlocks(t, local, false, strings.Repeat("a", repositoryBlockSize), "tail")
	restoreDeletionSample(t, other, second.ID, sample, false)
}

func deletionFixture(t *testing.T) (*repository.Local, repository.VersionInfo, repository.VersionInfo, string) {
	t.Helper()
	ctx := context.Background()
	local, err := repository.InitLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "sample"), strings.Repeat("a", repositoryBlockSize)+"tail")
	note := filepath.Join(src, "notes")
	writeFile(t, note, "note")
	opts := PackOptions{Password: "password"}
	if _, err := BackupRepository(ctx, local, src, opts); err != nil {
		t.Fatal(err)
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 1 {
		t.Fatalf("ListVersions = %v, %v", versions, err)
	}
	first := versions[0]
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	sample := strings.Repeat("b", repositoryBlockSize) + "tail"
	writeFile(t, filepath.Join(src, "sample"), sample)
	if _, err := BackupRepository(ctx, local, src, opts); err != nil {
		t.Fatal(err)
	}
	versions, err = local.ListVersions(ctx)
	if err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions = %v, %v", versions, err)
	}
	if err := local.PutBlock(ctx, repositoryBlockID([]byte("orphan")), strings.NewReader("orphan")); err != nil {
		t.Fatal(err)
	}
	for _, v := range versions {
		if v.ID != first.ID {
			return local, first, v, sample
		}
	}
	t.Fatal("second version missing")
	return nil, repository.VersionInfo{}, repository.VersionInfo{}, ""
}

func assertDeletionBlocks(t *testing.T, local *repository.Local, missing bool, contents ...string) {
	t.Helper()
	for _, content := range contents {
		id := repositoryBlockID([]byte(content))
		_, err := os.Stat(filepath.Join(local.Path(), "blocks", string(id)))
		if missing && !errors.Is(err, fs.ErrNotExist) || !missing && err != nil {
			t.Errorf("Stat(block %s) = %v, want missing=%v", id, err, missing)
		}
	}
}

func restoreDeletionSample(t *testing.T, local *repository.Local, id repository.VersionID, sample string, note bool) {
	t.Helper()
	dst := t.TempDir()
	if _, err := RestoreRepository(context.Background(), local, id, dst, RepositoryRestoreOptions{Password: "password"}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "sample")); got != sample {
		t.Fatal("restored sample differs")
	}
	_, err := os.Stat(filepath.Join(dst, "notes"))
	if note && err != nil || !note && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Stat(notes) = %v, want present=%v", err, note)
	}
}
