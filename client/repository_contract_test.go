package main

import (
	"bytes"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"client/internal/manager"
	"client/internal/repository"
)

func TestRepositoryVersionContract(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		store, err := repository.InitLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		checkRepositoryVersionContract(t, store)
	})
	t.Run("remote", func(t *testing.T) {
		password := rand.Text()
		srv, _ := startRemoteService(t, t.TempDir(), password)
		const username = "contract"
		registerRemoteAccount(t, srv.Client(), srv.URL, username, password)
		cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
		var session manager.RemoteSession
		defer func() { _ = session.Logout(t.Context()) }()
		targets, _, err := session.Login(t.Context(), srv.URL, username, password, string(cert))
		if err != nil || len(targets) != 1 {
			t.Fatalf("Login() = %v, %v, want one repository", targets, err)
		}
		store, err := session.OpenRemote(targets[0])
		if err != nil {
			t.Fatal(err)
		}
		checkRepositoryVersionContract(t, store)
	})
}

func checkRepositoryVersionContract(t *testing.T, store repository.Store) {
	t.Helper()
	ctx := t.Context()
	a := repository.BlockID(strings.Repeat("a", 64))
	b := repository.BlockID(strings.Repeat("b", 64))
	c := repository.BlockID(strings.Repeat("c", 64))
	const payload = "\xff\x00original"
	if err := store.PutBlock(ctx, b, strings.NewReader(payload)); err != nil {
		t.Fatalf("PutBlock(%s) = %v, want success", b, err)
	}
	query := []repository.BlockID{c, b, a, c, a, b}
	if got, err := store.MissingBlocks(ctx, query); err != nil || !slices.Equal(got, []repository.BlockID{a, c}) {
		t.Fatalf("MissingBlocks(%v) = %v, %v, want [%s %s]", query, got, err, a, c)
	}
	if err := store.PutBlock(ctx, b, strings.NewReader("replacement")); err != nil {
		t.Fatalf("PutBlock(%s) retry = %v, want success", b, err)
	}
	r, err := store.OpenBlock(ctx, b)
	if err != nil {
		t.Fatalf("OpenBlock(%s) = %v, want success", b, err)
	}
	data, err := io.ReadAll(r)
	closeErr := r.Close()
	if err != nil || closeErr != nil || string(data) != payload {
		t.Fatalf("OpenBlock(%s) payload = %q, read %v, close %v, want %q", b, data, err, closeErr, payload)
	}

	version := contractVersion(3, time.Unix(2, 0).UTC())
	version.BlockIDs = []repository.BlockID{a, b}
	if err := store.CommitVersion(ctx, version); err == nil {
		t.Fatal("CommitVersion() = nil, want missing block error")
	}
	checkContractVersionList(t, store)
	if _, err := store.ReadVersion(ctx, version.Info.ID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadVersion(%s) = %v, want fs.ErrNotExist", version.Info.ID, err)
	}

	if err := store.PutBlock(ctx, a, strings.NewReader("missing block")); err != nil {
		t.Fatalf("PutBlock(%s) = %v, want success", a, err)
	}
	commitContractVersion(t, store, version)
	checkContractVersionList(t, store, version.Info)
	checkContractVersion(t, store, version)

	retry := version
	commitContractVersion(t, store, retry)
	retry.BlockIDs = []repository.BlockID{b, a, b}
	commitContractVersion(t, store, retry)
	checkContractVersionList(t, store, version.Info)
	checkContractVersion(t, store, version)

	conflict := version
	conflict.Manifest = []byte("different manifest")
	if err := store.CommitVersion(ctx, conflict); err == nil {
		t.Fatal("CommitVersion() = nil, want version ID conflict")
	}
	checkContractVersionList(t, store, version.Info)
	checkContractVersion(t, store, version)

	tied := contractVersion(2, version.Info.CreatedAt)
	older := contractVersion(1, version.Info.CreatedAt.Add(-time.Second))
	commitContractVersion(t, store, older)
	commitContractVersion(t, store, tied)
	checkContractVersionList(t, store, tied.Info, version.Info, older.Info)
}

func contractVersion(id int, createdAt time.Time) repository.Version {
	return repository.Version{
		Info: repository.VersionInfo{
			ID:        repository.VersionID(fmt.Sprintf("%032x", id)),
			CreatedAt: createdAt,
		},
		Manifest: []byte{0xff, 0, byte(id)},
	}
}

func commitContractVersion(t *testing.T, store repository.Store, version repository.Version) {
	t.Helper()
	if err := store.CommitVersion(t.Context(), version); err != nil {
		t.Fatalf("CommitVersion(%+v) = %v, want success", version, err)
	}
}

func checkContractVersionList(t *testing.T, store repository.Store, want ...repository.VersionInfo) {
	t.Helper()
	got, err := store.ListVersions(t.Context())
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("ListVersions() = %v, %v, want %v", got, err, want)
	}
}

func checkContractVersion(t *testing.T, store repository.Store, want repository.Version) {
	t.Helper()
	got, err := store.ReadVersion(t.Context(), want.Info.ID)
	if err != nil || got.Info != want.Info || !slices.Equal(got.BlockIDs, want.BlockIDs) || !bytes.Equal(got.Manifest, want.Manifest) {
		t.Fatalf("ReadVersion(%s) = %+v, %v, want %+v", want.Info.ID, got, err, want)
	}
}
