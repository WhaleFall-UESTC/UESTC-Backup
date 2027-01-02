package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"flag"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"client/internal/manager"
	"client/internal/tasks"
)

var (
	recoveryTarget = flag.String("target", "", "换机恢复的 HTTPS 服务地址，留空启动本机测试服务")
	recoveryCA     = flag.String("ca", "", "测试服务的 PEM 公钥证书")
	recoveryStage  = flag.String("recovery-stage", "", "换机测试子进程的阶段")
)

type recoveryLogin struct {
	Address, Certificate       string
	User, Password, Passphrase string
}

func TestRemoteFreshRestore(t *testing.T) {
	if *recoveryStage != "" {
		runRecoveryClient(t)
		return
	}
	login := recoveryLogin{User: rand.Text(), Password: rand.Text(), Passphrase: rand.Text()}
	client := recoveryServer(t, &login)
	registerRemoteAccount(t, client, login.Address, login.User, login.Password)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// 两次启动只通过标准输入传递登录信息和备份口令，不传任务、仓库 ID 或版本 ID
	input, err := json.Marshal(login)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"backup", "restore"} {
		ok := t.Run(stage, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestRemoteFreshRestore$", "-test.v", "-recovery-stage="+stage)
			cmd.Dir = t.TempDir()
			cmd.Env = cmd.Environ()
			for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
				cmd.Env = append(cmd.Env, key+"="+cmd.Dir)
			}
			cmd.Stdin = bytes.NewReader(input)
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fatal(err)
			}
		})
		if !ok {
			return
		}
	}
}

func recoveryServer(t *testing.T, login *recoveryLogin) *http.Client {
	t.Helper()
	if *recoveryTarget == "" && *recoveryCA == "" {
		srv, _ := startRemoteService(t, t.TempDir(), login.Passphrase)
		login.Address = srv.URL
		login.Certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
		return srv.Client()
	}
	u, err := url.Parse(*recoveryTarget)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		t.Fatal("expected -target https://host:port")
	}
	cert, err := os.ReadFile(*recoveryCA)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(cert) {
		t.Fatal("expected a PEM certificate in -ca")
	}
	login.Address, login.Certificate = u.String(), string(cert)
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}},
	}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func runRecoveryClient(t *testing.T) {
	t.Helper()
	var login recoveryLogin
	if err := json.NewDecoder(os.Stdin).Decode(&login); err != nil {
		t.Fatal(err)
	}
	app := &App{ctx: t.Context()}
	if list := app.ListTasks(); list.Code != 0 || len(list.Tasks) != 0 {
		t.Fatal("expected empty tasks")
	}
	if list := app.ListHistory(); list.Code != 0 || len(list.History) != 0 {
		t.Fatal("expected empty history")
	}
	r := app.loginTest(login.Address, login.User, login.Password, login.Certificate)
	if r.Code != 0 || len(r.Targets) != 1 {
		t.Fatalf("LoginRemote() = %d, %s, want one repository", r.Code, r.Message)
	}
	t.Logf("client %s/%s: empty tasks and history, HTTPS login OK", runtime.GOOS, runtime.GOARCH)
	// 两个进程各自生成相同的样本，供还原端逐字节比对，不依赖备份端的源文件
	sample := append(bytes.Repeat([]byte{1}, 4<<20), bytes.Repeat([]byte{2}, 4<<20)...)
	switch *recoveryStage {
	case "backup":
		backupRecoveryVersions(t, app, r.Targets[0], login.Passphrase, sample)
	case "restore":
		sample[0]++
		restoreRecoveryVersions(t, app, r.Targets[0], login.Passphrase, sample)
	default:
		t.Fatal("unknown recovery stage")
	}
}

func backupRecoveryVersions(t *testing.T, app *App, path, pass string, sample []byte) {
	t.Helper()
	src := t.TempDir()
	task := tasks.Task{Name: "remote", Source: src, Destination: path, TargetKind: tasks.TargetRemote, Algorithm: "none"}
	if r := app.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	note := filepath.Join(src, remoteNote)
	writeFixture(t, note, []byte(noteText))
	for i, want := range []int{3, 1} {
		if i == 1 {
			sample[0]++
			if err := os.Remove(note); err != nil {
				t.Fatal(err)
			}
		}
		writeFixture(t, filepath.Join(src, remoteSample), sample)
		s := runRemoteJob(t, app.StartBackup(task.Name, pass))
		r := s.Result
		if s.State != manager.StateDone || r.Code != 0 || r.Skipped != 0 || r.UploadedBlocks != want || r.UploadedManifests != 1 {
			t.Fatalf("backup %d = %+v, want %d blocks and one manifest", i+1, r, want)
		}
		t.Logf("backup %d: uploaded blocks = %d, manifests = %d", i+1, r.UploadedBlocks, r.UploadedManifests)
	}
}

func restoreRecoveryVersions(t *testing.T, app *App, path, pass string, sample []byte) {
	t.Helper()
	repo := app.OpenRemoteRepository(path)
	if repo.Code != 0 || len(repo.Versions) != 2 {
		t.Fatalf("OpenRemoteRepository() = %+v, want two versions", repo)
	}
	// 版本列表从新到旧。旧版只取已删的笔记，新版完整还原，核对修改过的首块和复用的尾块
	for i, tc := range []struct {
		id    string
		files int
		name  string
		only  []string
		want  []byte
	}{
		{string(repo.Versions[1].ID), 2, remoteNote, []string{remoteNote}, []byte(noteText)},
		{string(repo.Versions[0].ID), 1, remoteSample, nil, sample},
	} {
		s := runRemoteJob(t, app.StartRepositoryVerify(path, tc.id, pass))
		if s.State != manager.StateDone || s.Result.Code != 0 || s.Result.Files != tc.files {
			t.Fatalf("verify version %d = %+v", i+1, s.Result)
		}
		tree := app.BrowseRepository(path, tc.id, pass)
		found := slices.ContainsFunc(tree.Records, func(r ArchiveRecord) bool { return r.Path == tc.name })
		if tree.Code != 0 || len(tree.Records) != tc.files || !found {
			t.Fatalf("browse version %d = %+v, want %d files including %s", i+1, tree, tc.files, tc.name)
		}
		opts := manager.RepositoryRestoreOptions{Dst: filepath.Join(t.TempDir(), "missing", "restore"), Password: pass, Only: tc.only}
		s = runRemoteJob(t, app.StartRepositoryRestore(path, tc.id, opts))
		if s.State != manager.StateDone || s.Result.Code != 0 || s.Result.Files != 1 {
			t.Fatalf("restore version %d = %+v, want one file", i+1, s.Result)
		}
		checkRestoredFile(t, opts.Dst, tc.name, tc.want)
		t.Logf("version %d verified, restored only %s, %d bytes matched", i+1, tc.name, len(tc.want))
	}
}

func checkRestoredFile(t *testing.T, dir, name string, want []byte) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != name {
		t.Fatalf("ReadDir(%s) = %v, %v, want only %s", dir, files, err, name)
	}
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("ReadFile(%s) = %d bytes, %v, want %d identical bytes", name, len(got), err, len(want))
	}
}
