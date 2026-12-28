package manager

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"client/internal/errs"
)

type testSessionStore map[string]string

func (s testSessionStore) load(origin string) (string, error) { return s[origin], nil }
func (s testSessionStore) save(origin, token string) error {
	s[origin] = token
	return nil
}
func (s testSessionStore) remove(origin string) error {
	delete(s, origin)
	return nil
}

func TestRememberedSession(t *testing.T) {
	useTempConfig(t)
	ctx := context.Background()
	store := testSessionStore{}
	var failure atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/login" {
			_, _ = io.WriteString(w, `{"token":"test-session","profile":{"username":"alice"}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-session" {
			t.Error("missing session token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if code := failure.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		switch r.URL.Path {
		case "/auth/profile":
			_, _ = io.WriteString(w, `{"username":"alice"}`)
		case "/repos":
			_, _ = io.WriteString(w, `[{"id":"alice"}]`)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	saved := &rememberedSession{store: store, origin: server.URL, certificate: string(certificate)}
	first := RemoteSession{remembered: saved}
	if _, _, err := first.Login(ctx, server.URL, "alice", "example-password", saved.certificate); err != nil {
		t.Fatal(err)
	}

	reopened := RemoteSession{remembered: saved}
	failure.Store(http.StatusServiceUnavailable)
	if _, _, err := reopened.Resume(ctx); err == nil || store[server.URL] == "" {
		t.Fatalf("Resume with unavailable server = %v, want error and preserved session", err)
	}
	failure.Store(0)
	targets, profile, err := reopened.Resume(ctx)
	if err != nil || profile.Username != "alice" || len(targets) != 1 || reopened.Workspace().Target() != targets[0] {
		t.Fatalf("Resume after reconnect = %v, %v, %v", targets, profile, err)
	}
	if _, err := reopened.OpenRemote(server.URL + "/repos/alice"); err != nil {
		t.Fatalf("OpenRemote after reconnect = %v", err)
	}
	failure.Store(http.StatusUnauthorized)
	if _, err := reopened.List(ctx); !errors.Is(err, errs.New(errs.RemoteLoginRequired)) || store[server.URL] != "" {
		t.Fatalf("Resume with rejected token = %v, want relogin and deleted credential", err)
	}

	store[server.URL] = "test-session"
	failure.Store(http.StatusServiceUnavailable)
	if err := reopened.Logout(ctx); err == nil || store[server.URL] != "" {
		t.Fatalf("Logout with unavailable server = %v, want error and deleted credential", err)
	}
}
