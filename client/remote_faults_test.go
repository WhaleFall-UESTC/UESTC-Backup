package main

import (
	"bytes"
	"crypto/rand"
	"encoding/pem"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
	"client/internal/tasks"
)

var staleCredential = flag.Bool("stale-credential-stdin", false, "从标准输入读取 Windows 演练用的过期口令")

func TestRemoteBackupFaults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int32
		code   errs.Code
		hint   string
	}{
		{"disconnect", 0, errs.IO, "检查网络"},
		{"disk-full", http.StatusInsufficientStorage, errs.IO, "释放空间"},
		{"session-expired", http.StatusUnauthorized, errs.RemoteLoginRequired, "重新登录"},
		{"stale-credential", 0, errs.WrongPassword, "重新解锁"},
		{"missing-credential", 0, errs.InvalidArgument, "解锁"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, src, cfg := t.TempDir(), t.TempDir(), t.TempDir()
			login, pass := rand.Text(), rand.Text()
			srv, probe := startRemoteService(t, data, pass)
			for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
				t.Setenv(key, cfg)
			}
			registerRemoteAccount(t, srv.Client(), srv.URL, "test", login)
			app := &App{ctx: t.Context()}
			signIn := func() string {
				t.Helper()
				cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
				r := app.loginTest(srv.URL, "test", login, string(cert))
				if r.Code != 0 || len(r.Targets) != 1 {
					t.Fatal(r.Message)
				}
				return r.Targets[0]
			}
			dst := signIn()
			// 故意只保留一版。若失败的备份误触发清理，唯一能还原的旧版就有丢失风险
			task := tasks.Task{
				Name: "remote", Source: src, Destination: dst, TargetKind: tasks.TargetRemote, Algorithm: "none",
				Retention: repository.Retention{Mode: "count", Value: 1},
			}
			if r := app.AddTask(task); r.Code != 0 {
				t.Fatal(r.Message)
			}
			sample := filepath.Join(src, remoteSample)
			old := []byte("first-part-12345")
			next := bytes.Repeat([]byte("second-part-6789"), 1<<15)
			writeFixture(t, sample, old)
			checkTransfer(t, app, probe, pass, 1)
			first := singleVersion(t, app, dst)
			writeFixture(t, sample, next)

			probe.lists.Store(0)
			// 模拟服务器在提交清单时拒绝请求。即使所有块都已传完，客户端也不能把这次备份算作成功
			probe.commitFailure.Store(tc.status)
			key := pass
			switch tc.name {
			case "disconnect":
				probe.interrupt.Store(true)
			case "stale-credential":
				key = rand.Text()
				if *staleCredential {
					if _, err := fmt.Fscan(os.Stdin, &key); err != nil {
						t.Fatal(err)
					}
				}
			case "missing-credential":
				key = ""
			}
			checkFailedBackup(t, app, key, tc.code, tc.hint)
			checkFailedTransfer(t, probe, tc.status != 0)
			if tc.status == http.StatusUnauthorized {
				signIn()
			}
			// 先用原版本还原并比对内容，再重试备份，避免重试上传的块掩盖之前的损坏
			checkRemoteSurvivor(t, app, dst, pass, old, first)
			s := runRemoteJob(t, app.StartBackup(task.Name, pass))
			if s.State != manager.StateDone || s.Result.Code != 0 || s.Result.ExpiredVersions != 1 || probe.deletes.Load() != 1 {
				t.Fatalf("retry = %+v, want one expired version", s.Result)
			}
			checkRemoteSurvivor(t, app, dst, pass, next, "")
			if probe.leaked.Load() {
				t.Fatal("plaintext in transfer")
			}
			checkRemoteDisk(t, data, pass)
			checkFaultConfig(t, app, login, pass, key)
			t.Log("previous version restored byte-for-byte; retry restored new bytes and expired one version")
		})
	}
}

func checkFailedTransfer(t *testing.T, probe *transferProbe, duringCommit bool) {
	t.Helper()
	if probe.interrupt.Load() || probe.commitFailure.Load() != 0 {
		t.Fatal("backup failed before reaching the injected fault")
	}
	if probe.lists.Load() != 0 || probe.deletes.Load() != 0 {
		t.Fatal("retention ran after failure")
	}
	if duringCommit {
		if probe.blocks.Load() != 1 || probe.manifests.Load() != 1 {
			t.Fatal("expected a block upload before the rejected commit")
		}
	} else if probe.blocks.Load() != 0 || probe.manifests.Load() != 0 {
		t.Fatal("unexpected upload after interruption or invalid credentials")
	}
}

func singleVersion(t *testing.T, app *App, dst string) repository.VersionID {
	t.Helper()
	r := app.OpenRemoteRepository(dst)
	if r.Code != 0 || len(r.Versions) != 1 {
		t.Fatalf("OpenRemoteRepository() = %+v, want one version", r)
	}
	return r.Versions[0].ID
}

func checkFailedBackup(t *testing.T, app *App, key string, code errs.Code, hint string) {
	t.Helper()
	w := app.remote.Workspace()
	r := app.StartBackup("remote", key)
	message := r.Message
	if key == "" {
		if r.Code != int(code) || r.JobID != "" {
			t.Fatalf("StartBackup(empty) = %+v, want rejection before a job starts", r)
		}
	} else {
		s := runRemoteJob(t, r)
		if s.State != manager.StateFailed || s.Result.Code != int(code) || s.Result.ExpiredVersions != 0 || s.Result.UploadedManifests != 0 {
			t.Fatalf("backup = %+v, want failure %d without publication or retention", s.Result, code)
		}
		message = s.Result.Message
		if code == errs.RemoteLoginRequired {
			checkExpiredSession(t, app, s.ID)
		}
		h, err := w.ListHistory()
		if err != nil || len(h) == 0 || h[0].State != manager.StateFailed || h[0].Error != message {
			t.Fatal("failure missing from history")
		}
	}
	if !strings.Contains(message, hint) {
		t.Errorf("backup message = %q, want %q", message, hint)
	}
	t.Logf("backup rejected: %s", message)
}

func assertHiddenJobs(t *testing.T, a *App, id string) {
	t.Helper()
	if r := a.ListHistory(); r.Code != 0 || len(r.History) != 0 {
		t.Fatalf("ListHistory() = %+v, want empty", r)
	}
	for _, s := range a.GetJobs() {
		if s.ID == id {
			t.Fatal("GetJobs returned another account's job")
		}
	}
	if r := a.CancelJob(id); r.Code == 0 {
		t.Fatalf("CancelJob(%s) succeeded outside owner's account", id)
	}
}

func checkExpiredSession(t *testing.T, app *App, id string) {
	t.Helper()
	assertHiddenJobs(t, app, id)
	if tasks := app.ListTasks(); tasks.Code != 0 || len(tasks.Tasks) != 0 {
		t.Fatalf("expired session tasks = %+v, want empty", tasks)
	}
}

func checkFaultConfig(t *testing.T, app *App, secrets ...string) {
	t.Helper()
	w := app.remote.Workspace()
	for _, path := range []func() (string, error){w.TasksPath, w.HistoryPath} {
		name, err := path()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if secret != "" && bytes.Contains(raw, []byte(secret)) {
				t.Fatal("credential in task or history")
			}
		}
	}
}
