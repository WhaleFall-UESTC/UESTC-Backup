package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"client/internal/errs"
)

func TestRepositoryUnlockConcurrent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	go func() { <-start; _, err := a.Unlock(ctx, "one", true); results <- err }()
	go func() { <-start; _, err := b.Unlock(ctx, "two", true); results <- err }()
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, errs.ErrWrongPassword) {
		t.Fatalf("Unlock(concurrent) = %v, %v, want one success and one WrongPassword", first, second)
	}
}

func TestRepositoryCodec(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	l, err := InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := l.Unlock(ctx, "correct", true)
	if err != nil {
		t.Fatal(err)
	}
	l, err = OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Unlock(ctx, "wrong", true); !errors.Is(err, errs.ErrWrongPassword) {
		t.Fatalf("Unlock(wrong) = %v, want WrongPassword", err)
	}
	reopened, err := l.Unlock(ctx, "correct", false)
	if err != nil {
		t.Fatal(err)
	}
	v := Version{Info: VersionInfo{ID: VersionID(strings.Repeat("a", 32)), CreatedAt: time.Now()}, Manifest: []byte("private path")}
	v.Manifest, err = c.SealManifest(v)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.OpenManifest(v)
	if err != nil || string(got) != "private path" {
		t.Fatalf("OpenManifest = %q, %v", got, err)
	}
	v.Info.CreatedAt = v.Info.CreatedAt.Add(time.Second)
	if _, err := reopened.OpenManifest(v); !errors.Is(err, errs.ErrCorrupted) {
		t.Fatalf("OpenManifest(changed) = %v, want Corrupted", err)
	}
}
