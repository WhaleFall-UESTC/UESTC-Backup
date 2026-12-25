package main

import (
	"crypto/rand"
	"encoding/pem"
	"slices"
	"testing"

	"client/internal/manager"
)

func (a *App) loginTest(address, username, password, certificate string) RemoteReply {
	a.remoteOrigin, a.remoteCert = address, certificate
	return a.LoginRemote(username, password)
}

func TestClientAccount(t *testing.T) {
	pass := rand.Text()
	srv, _ := startRemoteService(t, t.TempDir(), pass)
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	app := NewApp()
	app.ctx = t.Context()
	app.remoteOrigin, app.remoteCert = srv.URL, cert
	if r := app.RegisterRemote("alice", "alice@example.org", "", pass); r.Code != 0 {
		t.Fatal(r.Message)
	}
	if app.RegisterRemote("bob", "alice@example.org", "", pass).Code == 0 {
		t.Fatal("duplicate email accepted")
	}
	r := app.LoginRemote("alice@example.org", pass)
	want := manager.Profile{Username: "alice", Email: "alice@example.org", Avatar: "😅"}
	if r.Code != 0 || len(r.Targets) != 1 || r.Profile != want {
		t.Fatalf("LoginRemote(email) = %+v, want one repository and %+v", r, want)
	}
	dst := r.Targets[0]
	p := manager.Profile{Username: "alice2", Phone: "13800000001", Avatar: "🐳"}
	if changed := app.UpdateProfile(p); changed.Code != 0 || changed.Profile != p {
		t.Fatal("failed to save profile", changed.Message)
	}
	if app.LogoutRemote().Code != 0 || app.OpenRemoteRepository(dst).Code == 0 {
		t.Fatal("repository accessible after logout")
	}
	if app.LoginRemote("alice", pass).Code == 0 {
		t.Fatal("old login still works")
	}
	again := app.LoginRemote(p.Phone, pass)
	if again.Code != 0 || again.Profile != p || !slices.Equal(again.Targets, r.Targets) {
		t.Fatalf("LoginRemote(phone) = %+v, want profile %+v and original repository", again, p)
	}
}
