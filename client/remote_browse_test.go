package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
)

func TestRemoteBrowseDownloadsOnlyManifest(t *testing.T) {
	const password = "repository passphrase"
	store, versions, metadata := prepareRemoteBrowseFixture(t, password)
	app, path, probe := startRemoteBrowseFixture(t, store, versions, metadata)
	repo := app.OpenRemoteRepository(path)
	if repo.Code != 0 || len(repo.Versions) != 2 {
		t.Fatalf("OpenRemoteRepository() = %+v, want two versions", repo)
	}
	for i, v := range repo.Versions {
		r := app.BrowseRepository(path, string(v.ID), password)
		if r.Code != 0 || len(r.Records) != 2-i {
			t.Fatalf("BrowseRepository(%s) = %+v, want %d files", v.ID, r, 2-i)
		}
	}
	id := string(repo.Versions[0].ID)
	if r := app.BrowseRepository(path, id, "wrong"); r.Code != int(errs.WrongPassword) {
		t.Fatalf("BrowseRepository(wrong password) = %+v, want wrong password", r)
	}
	probe.corruptManifest.Store(true)
	if r := app.BrowseRepository(path, id, password); r.Code != int(errs.Corrupted) {
		t.Fatalf("BrowseRepository(corrupt manifest) = %+v, want corrupt manifest", r)
	}
	probe.corruptManifest.Store(false)
	if n := probe.downloads.Load(); n != 0 {
		t.Fatalf("block downloads after browsing = %d, want 0", n)
	}

	assertCorruptRemoteRestore(t, app, path, id, password)
	if n := probe.downloads.Load(); n == 0 {
		t.Fatal("no block downloaded during restore")
	}
	probe.expired.Store(true)
	if r := app.BrowseRepository(path, id, password); r.Code != int(errs.RemoteLoginRequired) {
		t.Fatalf("BrowseRepository(expired) = %+v, want login required", r)
	}
}

func prepareRemoteBrowseFixture(t *testing.T, password string) (*repository.Local, []repository.VersionInfo, []byte) {
	t.Helper()
	config := t.TempDir()
	for _, key := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(key, config)
	}
	dir, src := t.TempDir(), t.TempDir()
	store, err := repository.InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		writeFixture(t, filepath.Join(src, name), []byte(name))
		if _, err := backup.BackupRepository(t.Context(), store, src, backup.PackOptions{Password: password}); err != nil {
			t.Fatal(err)
		}
	}
	versions, err := store.ListVersions(t.Context())
	if err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions() = %v, %v, want two versions", versions, err)
	}
	metadata, err := os.ReadFile(filepath.Join(dir, ".encryption"))
	if err != nil {
		t.Fatal(err)
	}
	return store, versions, metadata
}

func assertCorruptRemoteRestore(t *testing.T, app *App, path, id, password string) {
	t.Helper()
	dst := t.TempDir()
	opts := manager.RepositoryRestoreOptions{Dst: dst, Password: password}
	s := runRemoteJob(t, app.StartRepositoryRestore(path, id, opts))
	if s.State != manager.StateFailed || s.Result.Code != int(errs.Corrupted) {
		t.Fatalf("restore result = %+v, want corrupt block failure", s.Result)
	}
	if files, err := os.ReadDir(dst); err != nil || len(files) != 0 {
		t.Fatalf("restore destination = %v, %v, want empty", files, err)
	}
}

type remoteBrowseProbe struct {
	downloads                atomic.Int32
	corruptManifest, expired atomic.Bool
}

func startRemoteBrowseFixture(t *testing.T, store *repository.Local, versions []repository.VersionInfo, metadata []byte) (*App, string, *remoteBrowseProbe) {
	t.Helper()
	probe := &remoteBrowseProbe{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"token":"session"}`))
	})
	mux.HandleFunc("GET /repos", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"test"}]`))
	})
	mux.HandleFunc("GET /repos/test/versions", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(versions)
	})
	mux.HandleFunc("GET /repos/test/encryption", func(w http.ResponseWriter, r *http.Request) {
		if probe.expired.Load() || r.Header.Get("Authorization") != "Bearer session" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(metadata)
	})
	mux.HandleFunc("GET /repos/test/versions/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := store.ReadVersion(r.Context(), repository.VersionID(r.PathValue("id")))
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if probe.corruptManifest.Load() {
			v.Manifest[len(v.Manifest)-1] ^= 1
		}
		_ = json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("GET /repos/test/blocks/{id}", func(w http.ResponseWriter, _ *http.Request) {
		probe.downloads.Add(1)
		_, _ = w.Write([]byte("corrupted block"))
	})

	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	app := &App{ctx: t.Context()}
	if r := app.loginTest(srv.URL, "alice", "account password", cert); r.Code != 0 {
		t.Fatal(r.Message)
	}
	return app, srv.URL + "/repos/test", probe
}
