package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"client/internal/repository"
)

func TestRetentionRestoresLastOverageVersion(t *testing.T) {
	local, first, second, sample := deletionFixture(t)
	ctx := t.Context()
	future := second.CreatedAt.Add(90 * 24 * time.Hour)
	n, err := ApplyRetention(ctx, local, repository.Retention{Mode: "days", Value: 7}, "password", future)
	if n != 1 || err != nil {
		t.Fatalf("ApplyRetention() = %d, %v, want one expired version", n, err)
	}
	versions, err := local.ListVersions(ctx)
	if err != nil || len(versions) != 1 || versions[0].ID != second.ID {
		t.Fatalf("ListVersions() = %v, %v, want %s removed and %s kept", versions, err, first.ID, second.ID)
	}
	assertDeletionBlocks(t, local, true, "note")
	assertDeletionBlocks(t, local, false, "tail", "orphan")
	restoreDeletionSample(t, local, second.ID, sample, false)
}

func TestRetentionKeepsOlderCopyWhenNewestBlockDamaged(t *testing.T) {
	local, first, second, _ := deletionFixture(t)
	v, err := local.ReadVersion(t.Context(), second.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range v.BlockIDs {
		if id != repositoryBlockID([]byte("tail")) {
			if err := os.WriteFile(filepath.Join(local.Path(), "blocks", string(id)), []byte("bad"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	n, err := ApplyRetention(t.Context(), local, repository.Retention{Mode: "count", Value: 1}, "password", time.Now())
	if n != 0 || err == nil {
		t.Fatalf("ApplyRetention() = %d, %v, want no deletions", n, err)
	}
	if _, err := VerifyRepository(t.Context(), local, first.ID, "password", VerifyOptions{}); err != nil {
		t.Fatal(err)
	}
}
