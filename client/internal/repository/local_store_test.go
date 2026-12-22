package repository

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestLocalPublishFailure(t *testing.T) {
	local, err := InitLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := BlockID(strings.Repeat("a", 64))
	failure := errors.New("read failed")
	src := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(failure))
	if err := local.PutBlock(context.Background(), id, src); !errors.Is(err, failure) {
		t.Fatalf("PutBlock(failed reader) = %v, want %v", err, failure)
	}
	if _, err := local.OpenBlock(context.Background(), id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenBlock(after failure) = %v, want missing", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := local.PutBlock(ctx, id, strings.NewReader("full")); !errors.Is(err, context.Canceled) {
		t.Fatalf("PutBlock(cancelled) = %v, want canceled", err)
	}
	if _, err := local.OpenBlock(context.Background(), id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenBlock(after cancel) = %v, want missing", err)
	}
}

func TestLocalStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	l, err := InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := BlockID(strings.Repeat("a", 64))
	v := Version{Info: VersionInfo{ID: VersionID(strings.Repeat("b", 32)), CreatedAt: time.Now()}, BlockIDs: []BlockID{id, id}, Manifest: []byte("manifest")}
	if err := l.CommitVersion(ctx, v); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("CommitVersion(missing) = %v, want missing block", err)
	}
	if err := l.PutBlock(ctx, id, strings.NewReader("block")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := l.CommitVersion(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	v.Manifest = []byte("changed")
	if err := l.CommitVersion(ctx, v); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("CommitVersion(conflict) = %v, want fs.ErrExist", err)
	}
	l, err = OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.ReadVersion(ctx, v.Info.ID)
	if err != nil || len(got.BlockIDs) != 1 || string(got.Manifest) != "manifest" {
		t.Fatalf("ReadVersion(%s) = %+v, %v", v.Info.ID, got, err)
	}
}
