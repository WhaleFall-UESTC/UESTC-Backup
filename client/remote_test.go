package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"client/internal/errs"
	"client/internal/tasks"
)

func TestRemoteTarget(t *testing.T) {
	config := t.TempDir()
	for _, key := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(key, config)
	}
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })
	password, token := rand.Text(), rand.Text()
	var expired atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", func(w http.ResponseWriter, r *http.Request) {
		var c struct{ Username, Password string }
		if json.NewDecoder(r.Body).Decode(&c) != nil || c.Password != password {
			http.Error(w, password, http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"token":%q}`, token+c.Username)
	})
	mux.HandleFunc("GET /repos", func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "+token)
		if !ok || expired.Load() {
			http.Error(w, token, http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `[{"id":%q},{"id":%q}]`, name, name+"-2")
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	app := &App{ctx: t.Context()}
	first := srv.URL + "/repos/alice"
	task := tasks.Task{Name: "remote", Source: t.TempDir(), TargetKind: tasks.TargetRemote, Destination: first + "-2", Algorithm: "lz77"}
	got := app.loginTest(srv.URL+"/", "alice", password, cert)
	if got.Code != 0 || !slices.Equal(got.Targets, []string{first, task.Destination}) {
		t.Fatalf("LoginRemote() = %+v, want both repositories", got)
	}
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	expired.Store(true)
	if r := app.SaveTask(task.Name, task); r.Code != int(errs.RemoteLoginRequired) || !strings.Contains(r.Message, "重新登录") {
		t.Fatalf("SaveTask() = %+v, want re-login", r)
	}
	expired.Store(false)
	if app.ListRemoteRepositories().Code == 0 {
		t.Fatal("expired session was reused")
	}
	if r := app.loginTest(srv.URL, "bob", password, cert); r.Code != 0 || slices.Contains(r.Targets, task.Destination) {
		t.Fatalf("LoginRemote() = %+v, want only bob's repositories", r)
	}
	if app.SaveTask(task.Name, task).Code == 0 {
		t.Fatal("saved previous account's repository")
	}
	if app.OpenRemoteRepository(task.Destination).Code != int(errs.RemoteLoginRequired) {
		t.Fatal("previous account's repository was still accessible")
	}
	bad := app.loginTest(srv.URL, "alice", "wrong", cert)
	if bad.Code == 0 || app.ListRemoteRepositories().Code == 0 {
		t.Fatal("failed login retained the old session")
	}
	checkReopenedRemote(t, srv.URL, cert, task, password, token, logs.String()+fmt.Sprint(got, bad))
}

func checkReopenedRemote(t *testing.T, url, cert string, task tasks.Task, password, token, output string) {
	t.Helper()
	reopened := &App{ctx: t.Context()}
	if r := reopened.ListTasks(); r.Code != 0 || len(r.Tasks) != 0 {
		t.Fatalf("guest ListTasks() = %+v, want empty", r)
	}
	if r := reopened.loginTest(url, "alice", password, cert); r.Code != 0 {
		t.Fatal(r.Message)
	}
	list := reopened.ListTasks()
	if list.Code != 0 || len(list.Tasks) != 1 || list.Tasks[0].Destination != task.Destination || list.Tasks[0].TargetKind != tasks.TargetRemote {
		t.Fatalf("ListTasks() = %+v, want saved remote target", list)
	}
	path, err := reopened.remote.Workspace().TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, password) || strings.Contains(output, token) ||
		bytes.Contains(raw, []byte(password)) || bytes.Contains(raw, []byte(token)) {
		t.Fatal("credential leaked to task, log or reply")
	}
}

func TestRemoteRejectsUnsafeConnections(t *testing.T) {
	var redirected atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/login" {
			redirected.Store(true)
		}
		http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	app := &App{ctx: t.Context()}
	for _, addr := range []string{"http://example.org", "https://u:pw@example.org", srv.URL + "?token=secret", srv.URL + "#fragment", srv.URL + "/repos/abc"} {
		if got := app.loginTest(addr, "alice", "example", cert); got.Code != int(errs.InvalidArgument) || strings.Contains(got.Message, addr) {
			t.Fatalf("unexpected URL result: %v", got.Code)
		}
	}
	if got := app.loginTest(srv.URL, "alice", "example", ""); got.Code == 0 || !strings.Contains(got.Message, "证书") {
		t.Fatal("untrusted certificate not rejected")
	}
	if got := app.loginTest(srv.URL, "alice", "example", cert); got.Code == 0 || redirected.Load() {
		t.Fatal("login followed redirect")
	}
}
