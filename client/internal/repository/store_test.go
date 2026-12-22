package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type memoryStore struct {
	blocks   map[BlockID][]byte
	versions map[VersionID]Version
}

var _ Store = (*memoryStore)(nil)

func (s *memoryStore) MissingBlocks(ctx context.Context, ids []BlockID) ([]BlockID, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	missing := make([]BlockID, 0)
	for _, id := range ids {
		if _, ok := s.blocks[id]; !ok {
			missing = append(missing, id)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing), nil
}

func (s *memoryStore) PutBlock(ctx context.Context, id BlockID, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.blocks[id]; ok {
		return nil
	}
	data, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.blocks[id] = data
	return nil
}

func (s *memoryStore) OpenBlock(ctx context.Context, id BlockID) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, ok := s.blocks[id]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *memoryStore) CommitVersion(ctx context.Context, version Version) error {
	missing, err := s.MissingBlocks(ctx, version.BlockIDs)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing blocks: %v", missing)
	}
	version.BlockIDs = slices.Clone(version.BlockIDs)
	slices.Sort(version.BlockIDs)
	version.BlockIDs = slices.Compact(version.BlockIDs)
	version.Info.CreatedAt = version.Info.CreatedAt.UTC()
	if prior, ok := s.versions[version.Info.ID]; ok {
		if prior.Info == version.Info && slices.Equal(prior.BlockIDs, version.BlockIDs) &&
			bytes.Equal(prior.Manifest, version.Manifest) {
			return nil
		}
		return errors.New("version conflict")
	}
	version.Manifest = bytes.Clone(version.Manifest)
	s.versions[version.Info.ID] = version
	return nil
}

func (s *memoryStore) ListVersions(ctx context.Context) ([]VersionInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	list := make([]VersionInfo, 0, len(s.versions))
	for _, version := range s.versions {
		list = append(list, version.Info)
	}
	sortVersions(list)
	return list, nil
}

func (s *memoryStore) ReadVersion(ctx context.Context, id VersionID) (Version, error) {
	if err := ctx.Err(); err != nil {
		return Version{}, err
	}
	version, ok := s.versions[id]
	if !ok {
		return Version{}, fs.ErrNotExist
	}
	version.Manifest = bytes.Clone(version.Manifest)
	version.BlockIDs = slices.Clone(version.BlockIDs)
	return version, nil
}

func TestStoreTwoVersions(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{blocks: map[BlockID][]byte{}, versions: map[VersionID]Version{}}
	const size = 4 << 20
	a := strings.Repeat("A", size)
	b := strings.Repeat("B", size)
	a2 := "C" + a[1:]
	note := "note\n"
	ids := map[string]BlockID{}
	payloads := map[BlockID]string{}
	for _, data := range []string{a, b, a2, note} {
		id := BlockID(fmt.Sprintf("%x", sha256.Sum256([]byte(data))))
		ids[data] = id
		payloads[id] = data
	}
	v1 := Version{Info: VersionInfo{"00000000000000000000000000000001", time.Unix(1, 0).UTC()},
		BlockIDs: []BlockID{ids[a], ids[b], ids[note]}, Manifest: []byte(`{"样本.bin":["A","B"],"笔记.txt":["N"]}`)}
	v2 := Version{Info: VersionInfo{"00000000000000000000000000000002", time.Unix(2, 0).UTC()},
		BlockIDs: []BlockID{ids[a2], ids[b]}, Manifest: []byte(`{"样本.bin":["A2","B"]}`)}
	for _, id := range v1.BlockIDs {
		if err := store.PutBlock(ctx, id, strings.NewReader(payloads[id])); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CommitVersion(ctx, v1); err != nil {
		t.Fatal(err)
	}
	checkMissingVersion(ctx, t, store, v1.Info, v2)
	missing, err := store.MissingBlocks(ctx, append(slices.Clone(v2.BlockIDs), ids[a2]))
	if err != nil || !slices.Equal(missing, []BlockID{ids[a2]}) {
		t.Fatalf("MissingBlocks() = %v, %v, want A2", missing, err)
	}
	checkPartialBlock(ctx, t, store, ids[a2])
	for _, id := range missing {
		if err := store.PutBlock(ctx, id, strings.NewReader(payloads[id])); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.PutBlock(ctx, ids[b], strings.NewReader("retry")); err != nil {
		t.Fatal(err)
	}
	if err := store.CommitVersion(ctx, v2); err != nil {
		t.Fatal(err)
	}
	v2Retry := v2
	v2Retry.BlockIDs = []BlockID{ids[b], ids[a2], ids[b]}
	checkVersionRetry(ctx, t, store, v2Retry)
	if got, err := store.ListVersions(ctx); err != nil || !reflect.DeepEqual(got, []VersionInfo{v2.Info, v1.Info}) {
		t.Fatalf("ListVersions() = %v, %v, want v2 and v1", got, err)
	}
	for _, v := range []Version{v1, v2} {
		checkStoredVersion(ctx, t, store, v, payloads)
	}
	if len(store.blocks) != 4 {
		t.Fatalf("block count = %d, want 4", len(store.blocks))
	}
}

func checkMissingVersion(ctx context.Context, t *testing.T, store Store, existing VersionInfo, pending Version) {
	t.Helper()
	if err := store.CommitVersion(ctx, pending); err == nil {
		t.Fatal("CommitVersion accepted a missing block")
	}
	if _, err := store.ReadVersion(ctx, pending.Info.ID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadVersion() = %v, want not exist", err)
	}
	if got, err := store.ListVersions(ctx); err != nil || !reflect.DeepEqual(got, []VersionInfo{existing}) {
		t.Fatalf("ListVersions() = %v, %v, want only v1", got, err)
	}
}

func checkPartialBlock(ctx context.Context, t *testing.T, store Store, id BlockID) {
	t.Helper()
	if err := store.PutBlock(ctx, id, io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))); err == nil {
		t.Fatal("PutBlock accepted a partial stream")
	}
	if _, err := store.OpenBlock(ctx, id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenBlock() = %v, want not exist", err)
	}
}

func checkVersionRetry(ctx context.Context, t *testing.T, store Store, retry Version) {
	t.Helper()
	if err := store.CommitVersion(ctx, retry); err != nil {
		t.Fatal(err)
	}
	retry.Manifest = []byte("different")
	if err := store.CommitVersion(ctx, retry); err == nil {
		t.Fatal("CommitVersion accepted conflicting content")
	}
}

func checkStoredVersion(ctx context.Context, t *testing.T, store Store, want Version, payloads map[BlockID]string) {
	t.Helper()
	got, err := store.ReadVersion(ctx, want.Info.ID)
	expected := slices.Clone(want.BlockIDs)
	slices.Sort(expected)
	if err != nil || !bytes.Equal(got.Manifest, want.Manifest) || !slices.Equal(got.BlockIDs, expected) {
		t.Fatalf("ReadVersion(%s) = %+v, %v, want %+v", want.Info.ID, got, err, want)
	}
	for _, id := range got.BlockIDs {
		r, err := store.OpenBlock(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if closeErr := r.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || string(data) != payloads[id] {
			t.Fatalf("OpenBlock(%s) did not return the stored payload: %v", id, err)
		}
	}
}
