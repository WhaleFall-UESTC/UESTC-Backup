package main

import (
	"bytes"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestRemoteDeleteAndRetention(t *testing.T) {
	cfg := t.TempDir()
	for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, cfg)
	}
	login, pass := rand.Text(), rand.Text()
	srv, probe := startRemoteService(t, t.TempDir(), pass)
	registerRemoteAccount(t, srv.Client(), srv.URL, "alice", login)
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	app := &App{ctx: t.Context()}
	reply := app.LoginRemote(srv.URL, "alice", login, cert)
	if reply.Code != 0 || len(reply.Targets) != 1 {
		t.Fatal(reply.Message)
	}
	dst, src := reply.Targets[0], t.TempDir()
	task := tasks.Task{Name: "remote", TargetKind: tasks.TargetRemote, Source: src, Destination: dst, Algorithm: "none"}
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	sample := append(bytes.Repeat([]byte("first-part-12345"), 1<<18), bytes.Repeat([]byte("second-part-6789"), 1<<18)...)
	note := filepath.Join(src, remoteNote)
	writeFixture(t, note, []byte(noteText))
	writeFixture(t, filepath.Join(src, remoteSample), sample)
	checkTransfer(t, app, probe, pass, 3)
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	sample[0]++
	writeFixture(t, filepath.Join(src, remoteSample), sample)
	checkTransfer(t, app, probe, pass, 1)
	kept := deleteRemoteFirstVersion(t, app, dst, pass)
	checkRemoteSurvivor(t, app, dst, pass, sample, kept)

	task.Retention = repository.Retention{Mode: "count", Value: 1}
	if r := app.SaveTask(task.Name, task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	sample[0]++
	writeFixture(t, filepath.Join(src, remoteSample), sample)
	s := runRemoteJob(t, app.StartBackup(task.Name, pass))
	if s.State != manager.StateDone || s.Result.ExpiredVersions != 1 || s.Result.RetentionWarning != "" {
		t.Fatalf("retention = %+v", s.Result)
	}
	checkRemoteSurvivor(t, app, dst, pass, sample, "")
	if probe.leaked.Load() {
		t.Fatal("plaintext leaked in request")
	}
}

func deleteRemoteFirstVersion(t *testing.T, app *App, dst, pass string) repository.VersionID {
	t.Helper()
	repo := app.OpenRemoteRepository(dst)
	if repo.Code != 0 || len(repo.Versions) != 2 {
		t.Fatal(repo)
	}
	old, kept := repo.Versions[1].ID, repo.Versions[0].ID
	if r := app.DeleteRepositoryVersion(dst, string(old), "bad"); r.Code != int(errs.WrongPassword) {
		t.Fatalf("wrong password = %+v", r)
	}
	if r := app.DeleteRepositoryVersion(dst, string(old), pass); r.Code != 0 || r.ID != old {
		t.Fatalf("delete = %+v", r)
	}
	remote, err := app.remote.OpenRemote(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.DeleteVersion(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	loggedOut := &App{ctx: t.Context()}
	if r := loggedOut.DeleteRepositoryVersion(dst, string(kept), pass); r.Code != int(errs.RemoteLoginRequired) {
		t.Fatalf("logged out = %+v", r)
	}
	return kept
}

func checkRemoteSurvivor(t *testing.T, app *App, path, password string, sample []byte, want repository.VersionID) {
	t.Helper()
	r := app.OpenRemoteRepository(path)
	if r.Code != 0 || len(r.Versions) != 1 {
		t.Fatalf("versions = %+v, want one version", r)
	}
	id := r.Versions[0].ID
	if want != "" && id != want {
		t.Fatalf("version = %s, want %s", id, want)
	}
	dst := t.TempDir()
	opts := manager.RepositoryRestoreOptions{Dst: dst, Password: password}
	if s := runRemoteJob(t, app.StartRepositoryRestore(path, string(id), opts)); s.State != manager.StateDone {
		t.Fatal(s.Result)
	}
	got, err := os.ReadFile(filepath.Join(dst, remoteSample))
	if err != nil || !bytes.Equal(got, sample) {
		t.Fatal("restored sample differs")
	}
	if _, err := os.Stat(filepath.Join(dst, remoteNote)); !os.IsNotExist(err) {
		t.Error("old note restored")
	}
}
