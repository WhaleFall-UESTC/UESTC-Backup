package main

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
	"client/internal/tasks"
)

const (
	remoteSample = "样本-58.bin"
	remoteNote   = "笔记-58.txt"
	remoteDir    = "非公开文件夹"
	noteText     = "只有第一版有的笔记"
)

type transferProbe struct {
	proxy                        *httputil.ReverseProxy
	password                     string
	leaked                       atomic.Bool
	blocks, manifests, downloads atomic.Int32
	interrupt                    atomic.Bool
	commitFailure                atomic.Int32
	lists, deletes               atomic.Int32
}

// JSON 里清单经过 base64 编码，须解码后再检查明文。
func (p *transferProbe) checkManifest(r *http.Request) {
	body, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	var v repository.Version
	if err != nil || json.Unmarshal(body, &v) != nil || len(v.Manifest) == 0 || hasPlaintext(v.Manifest, p.password) {
		p.leaked.Store(true)
	}
}

func (p *transferProbe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 在 TLS 终点检查请求行、请求头和内容，不把认证头写进测试日志
	raw, err := httputil.DumpRequest(r, true)
	if err != nil || hasPlaintext(raw, p.password) {
		p.leaked.Store(true)
	}
	switch {
	case strings.Contains(r.URL.Path, "/blocks/") && r.Method == "PUT":
		if p.interrupt.Swap(false) {
			r.Body = http.MaxBytesReader(w, r.Body, 32)
			break
		}
		p.blocks.Add(1)
	case strings.Contains(r.URL.Path, "/blocks/") && r.Method == "GET":
		p.downloads.Add(1)
	case strings.HasSuffix(r.URL.Path, "/versions") && r.Method == "POST":
		p.checkManifest(r)
		p.manifests.Add(1)
		if status := p.commitFailure.Swap(0); status != 0 {
			w.WriteHeader(int(status))
			return
		}
	case strings.HasSuffix(r.URL.Path, "/versions") && r.Method == "GET":
		p.lists.Add(1)
	case r.Method == "DELETE":
		p.deletes.Add(1)
	}
	p.proxy.ServeHTTP(w, r)
}

// 用真实服务端落盘，代理只统计请求并在指定的一次上传中途断流
func startRemoteService(t *testing.T, data, password string) (*httptest.Server, *transferProbe) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "server.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, ".")
	build.Dir = "../server"
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build server: %v %s", err, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	target := &url.URL{Scheme: "https", Host: addr}
	probe := &transferProbe{proxy: httputil.NewSingleHostReverseProxy(target), password: password}
	srv := httptest.NewTLSServer(probe)
	t.Cleanup(srv.Close)
	probe.proxy.Transport = srv.Client().Transport
	pair := srv.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "server.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	writeFixture(t, filepath.Join(dir, "server.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}))
	cmd := exec.CommandContext(t.Context(), exe, "-addr", addr, "-data", data, "-cert", "server.crt", "-key", "server.key")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn)
	logs, err := os.Create(filepath.Join(data, "requests.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	cmd.Stdout, cmd.Stderr = logs, logs
	_ = ln.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for range 100 {
		resp, err := srv.Client().Get(target.String() + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			return srv, probe
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server not ready")
	return nil, nil
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func registerRemoteAccount(t *testing.T, client *http.Client, address, username, password string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	res, err := client.Post(address+"/auth/register", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatal(res.Status)
	}
}

func TestRemoteBackupVersions(t *testing.T) {
	data, src := t.TempDir(), t.TempDir()
	login, pass := rand.Text(), rand.Text()
	srv, probe := startRemoteService(t, data, pass)
	registerRemoteAccount(t, srv.Client(), srv.URL, "alice", login)
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	open := func() (*App, string) {
		t.Helper()
		cfg := t.TempDir()
		for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
			t.Setenv(k, cfg)
		}
		app := &App{ctx: t.Context()}
		reply := app.loginTest(srv.URL, "alice", login, cert)
		if reply.Code != 0 || len(reply.Targets) != 1 {
			t.Fatal(reply.Message)
		}
		return app, reply.Targets[0]
	}
	app, dst := open()
	task := tasks.Task{Name: "remote", Source: src, Destination: dst, TargetKind: tasks.TargetRemote, Algorithm: "none"}
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	// 样本恰好占两个 4 MiB 块，笔记单独占一块。用三次备份的实际上传量检查跨版本复用
	first := append(bytes.Repeat([]byte("first-part-12345"), 1<<18), bytes.Repeat([]byte("second-part-6789"), 1<<18)...)
	second := bytes.Clone(first)
	second[0]++
	if err := os.Mkdir(filepath.Join(src, remoteDir), 0700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(src, remoteDir, remoteNote)
	writeFixture(t, note, []byte(noteText))
	writeFixture(t, filepath.Join(src, remoteSample), first)
	checkTransfer(t, app, probe, pass, 3)
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(src, remoteSample), second)
	// 改一个字节只重传第一个块，删除笔记只改变清单。紧接着再备份一次就只需上传清单
	checkTransfer(t, app, probe, pass, 1)
	checkTransfer(t, app, probe, pass, 0)
	if s := runRemoteJob(t, app.StartBackup("remote", rand.Text())); s.Result.Code != int(errs.WrongPassword) {
		t.Fatal("wrong passphrase accepted")
	}
	probe.interrupt.Store(true)
	writeFixture(t, filepath.Join(src, remoteSample), []byte("interrupted"))
	if s := runRemoteJob(t, app.StartBackup("remote", pass)); s.State != manager.StateFailed || probe.interrupt.Load() {
		t.Fatal("interruption not detected")
	}
	clean, path := open()
	verifyRemoteCopies(t, clean, path, pass, first, second)
	if r := clean.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	checkRemotePartialBackup(t, clean, src, pass)
	if probe.leaked.Load() {
		t.Fatal("unexpected plaintext in request")
	}
	checkRemoteDisk(t, data, pass)
}

func checkRemotePartialBackup(t *testing.T, app *App, src, password string) {
	t.Helper()
	const skipped = "unreadable.txt"
	writeFixture(t, filepath.Join(src, remoteSample), []byte("partial fixture"))
	writeFixture(t, filepath.Join(src, skipped), []byte(noteText))
	removed := false
	stop := manager.Subscribe(func(s manager.Snapshot) {
		if s.State == manager.StateRunning && s.TotalFiles == 2 && !removed {
			removed = true
			if err := os.Remove(filepath.Join(src, skipped)); err != nil {
				t.Error(err)
			}
		}
	})
	defer stop()

	s := runRemoteJob(t, app.StartBackup("remote", password))
	r := s.Result
	if s.State != manager.StateDone || r == nil || r.Code != int(errs.PartialBackup) ||
		r.Files != 1 || r.Bytes != int64(len("partial fixture")) ||
		r.Skipped != 1 || len(r.Skips) != 1 || r.Skips[0].Path != skipped ||
		r.UploadedBlocks != 1 || r.UploadedManifests != 1 {
		t.Fatalf("remote backup = %+v, result = %+v, want one saved file and one skip", s, r)
	}
	runs, err := app.remote.Workspace().ListHistory()
	if err != nil || len(runs) == 0 || runs[0].State != s.State || runs[0].Code != r.Code ||
		runs[0].Skipped != r.Skipped || len(runs[0].Skips) != 1 || runs[0].Skips[0] != r.Skips[0] {
		t.Fatalf("history = %+v, %v, want remote backup result %+v", runs, err, r)
	}
}

func runRemoteJob(t *testing.T, r JobReply) manager.Snapshot {
	t.Helper()
	if r.Code != 0 {
		t.Fatal(r.Message)
	}
	return waitJob(t, r.JobID)
}

func checkTransfer(t *testing.T, app *App, p *transferProbe, password string, want int) {
	t.Helper()
	s := runRemoteJob(t, app.StartBackup("remote", password))
	if s.State != manager.StateDone || s.Result.Code != 0 || s.Result.Skipped != 0 {
		t.Fatalf("backup: %+v", s.Result)
	}
	blocks, manifests := int(p.blocks.Swap(0)), int(p.manifests.Swap(0))
	t.Logf("PUT blocks = %d, POST manifests = %d", blocks, manifests)
	if blocks != want || manifests != 1 || p.downloads.Load() != 0 || s.Result.UploadedBlocks != want || s.Result.UploadedManifests != 1 {
		t.Fatalf("unexpected traffic, want %d blocks, 1 manifest and no downloads", want)
	}
}

func verifyRemoteCopies(t *testing.T, app *App, path, pass string, first, second []byte) {
	t.Helper()
	if len(app.ListTasks().Tasks) != 0 {
		t.Fatal("expected a clean client")
	}
	repo := app.OpenRemoteRepository(path)
	if repo.Code != 0 || len(repo.Versions) != 3 {
		t.Fatalf("versions: %+v", repo)
	}
	for i, want := range [][]byte{first, second} {
		id := string(repo.Versions[2-i].ID)
		if s := runRemoteJob(t, app.StartRepositoryVerify(path, id, pass)); s.State != manager.StateDone {
			t.Fatal(s.Result)
		}
		if r := app.BrowseRepository(path, id, pass); r.Code != 0 {
			t.Fatal(r.Message)
		}
		dst := t.TempDir()
		opts := manager.RepositoryRestoreOptions{Dst: dst, Password: pass}
		if s := runRemoteJob(t, app.StartRepositoryRestore(path, id, opts)); s.State != manager.StateDone {
			t.Fatal(s.Result)
		}
		got, err := os.ReadFile(filepath.Join(dst, remoteSample))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("version %d: sample mismatch", i+1)
		}
		note, err := os.ReadFile(filepath.Join(dst, remoteDir, remoteNote))
		if i == 0 && string(note) != noteText || i == 1 && !os.IsNotExist(err) {
			t.Fatalf("version %d: wrong note", i+1)
		}
	}
}

func hasPlaintext(raw []byte, password string) bool {
	for _, text := range []string{remoteSample, remoteNote, remoteDir, noteText, password, "first-part-12345", "second-part-6789"} {
		if bytes.Contains(raw, []byte(text)) {
			return true
		}
	}
	return false
}

func checkRemoteDisk(t *testing.T, dir, password string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if hasPlaintext([]byte(path), password) {
			return fmt.Errorf("plaintext path on server")
		}
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if hasPlaintext(raw, password) {
			return fmt.Errorf("plaintext leaked to server")
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
