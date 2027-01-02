package main

import (
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"client/internal/manager"
	"client/internal/tasks"
)

func accountClient(t *testing.T) (*App, string) {
	t.Helper()
	pass := rand.Text()
	// 先用正常的 Go 模块缓存编译服务端，再隔离桌面端的配置目录
	srv, _ := startRemoteService(t, t.TempDir(), pass)
	cfg := t.TempDir()
	for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, cfg)
	}
	a := NewApp()
	a.ctx = t.Context()
	a.remoteOrigin = srv.URL
	a.remoteCert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	for _, u := range []string{"alice", "bob"} {
		if r := a.RegisterRemote(u, u+"@example.org", "", pass); r.Code != 0 {
			t.Fatalf("RegisterRemote(%s) = %+v, want success", u, r)
		}
	}
	return a, pass
}

func signInAs(t *testing.T, a *App, name, pass string) string {
	t.Helper()
	r := a.LoginRemote(name, pass)
	if r.Code != 0 || len(r.Targets) != 1 {
		t.Fatalf("LoginRemote(%s) = %+v, want one repository", name, r)
	}
	return r.Targets[0]
}

func onlyTask(t *testing.T, a *App, source string) tasks.Task {
	t.Helper()
	r := a.ListTasks()
	if r.Code != 0 || len(r.Tasks) != 1 || r.Tasks[0].Source != source {
		t.Fatalf("ListTasks() = %+v, want only source %q", r, source)
	}
	return r.Tasks[0]
}

func TestAccountTaskIsolation(t *testing.T) {
	a, pass := accountClient(t)
	// 游客和两个账号使用同一个任务名，靠不同的源目录区分。只按名称查找就会取错任务
	task := tasks.Task{Name: "same", Source: t.TempDir(), Algorithm: "none", Destination: filepath.Join(t.TempDir(), "test.dbkp")}
	if r := a.AddTask(task); r.Code != 0 {
		t.Fatal(r.Message)
	}
	signInAs(t, a, "alice", pass)
	private := task
	private.Source = t.TempDir()
	private.Destination = filepath.Join(t.TempDir(), "private.dbkp")
	writeFixture(t, filepath.Join(private.Source, "one.txt"), []byte("one"))
	if r := a.AddTask(private); r.Code != 0 {
		t.Fatalf("AddTask(same) = %+v, want independent name", r)
	}
	id := onlyTask(t, a, private.Source).ID
	snap := runRemoteJob(t, a.StartBackup(task.Name, ""))
	if snap.State != manager.StateDone || snap.TaskID != id {
		t.Fatalf("StartBackup(same) = %+v, want Alice's task", snap)
	}
	p := manager.Profile{Username: "renamed", Phone: "13800000001", Avatar: "😅"}
	if r := a.UpdateProfile(p); r.Code != 0 {
		t.Fatal(r.Message)
	}
	if r := a.LogoutRemote(); r.Code != 0 {
		t.Fatal(r.Message)
	}
	onlyTask(t, a, task.Source)
	assertHiddenJobs(t, a, snap.ID)
	signInAs(t, a, "bob", pass)
	assertNoTaskAccess(t, a, private)
	assertHiddenJobs(t, a, snap.ID)
	other := private
	other.Source = t.TempDir()
	other.Destination = filepath.Join(t.TempDir(), "b.dbkp")
	if r := a.AddTask(other); r.Code != 0 {
		t.Fatal(r.Message)
	}
	onlyTask(t, a, other.Source)
	if r := a.LoginRemote("bob", rand.Text()); r.Code == 0 {
		t.Fatal("invalid login succeeded")
	}
	onlyTask(t, a, task.Source)
	// 换一个客户端实例并使用修改后的账号资料登录，验证任务和历史仍归原账号所有
	fresh := &App{ctx: t.Context(), remoteOrigin: a.remoteOrigin, remoteCert: a.remoteCert}
	onlyTask(t, fresh, task.Source)
	signInAs(t, fresh, p.Phone, pass)
	if got := onlyTask(t, fresh, private.Source); got.ID != id {
		t.Errorf("saved ID = %s, want %s", got.ID, id)
	}
	if runs := fresh.ListHistory(); runs.Code != 0 || len(runs.History) != 1 || runs.History[0].TaskID != id {
		t.Fatalf("ListHistory() = %+v, want Alice's run", runs)
	}
}

func assertNoTaskAccess(t *testing.T, a *App, task tasks.Task) {
	t.Helper()
	if r := a.ListTasks(); r.Code != 0 || len(r.Tasks) != 0 {
		t.Fatalf("ListTasks(other) = %+v, want empty", r)
	}
	if a.SaveTask(task.Name, task).Code == 0 || a.StartBackup(task.Name, "").Code == 0 || a.DeleteTask(task.Name, true).Code == 0 {
		t.Fatal("another account could change, run or delete the task")
	}
	if _, err := os.Stat(task.Destination); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyRemoteTaskIsolation(t *testing.T) {
	a, pass := accountClient(t)
	dstA := signInAs(t, a, "alice", pass)
	dstB := signInAs(t, a, "bob", pass)
	path, old := writeLegacyTasks(t, dstA, dstB)
	guest := NewApp()
	if r := guest.ListTasks(); r.Code != 0 || len(r.Tasks) != 0 {
		t.Fatalf("guest ListTasks() = %+v, want empty", r)
	}
	for _, u := range old[:2] {
		signInAs(t, a, u.Name+"@example.org", pass)
		onlyTask(t, a, u.Source)
		if h := a.ListHistory(); h.Code != 0 || len(h.History) != 1 || h.History[0].TaskID != u.ID {
			t.Fatalf("legacy history = %+v, want %s", h, u.ID)
		}
		if r := a.DeleteTask(u.Name, false); r.Code != 0 {
			t.Fatal(r.Message)
		}
	}
	signInAs(t, a, "alice", pass)
	if r := a.ListTasks(); r.Code != 0 || len(r.Tasks) != 0 {
		t.Fatalf("deleted task reappeared: %+v", r)
	}
	if saved, err := tasks.Load(path); err != nil || len(saved) != 3 {
		t.Fatalf("legacy file = %v, %v, want unchanged", saved, err)
	}
}

func writeLegacyTasks(t *testing.T, dstA, dstB string) (string, []tasks.Task) {
	t.Helper()
	dir, err := manager.ConfigDirPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := []tasks.Task{
		{ID: "a", Name: "Alice", Source: "a-source", TargetKind: tasks.TargetRemote, Destination: dstA},
		{ID: "b", Name: "Bob", Source: "b-source", TargetKind: tasks.TargetRemote, Destination: dstB},
		{ID: "old", Name: "unknown", Source: "unknown-source", TargetKind: tasks.TargetArchive},
	}
	path := filepath.Join(dir, "tasks.json")
	if err := tasks.Save(path, old); err != nil {
		t.Fatal(err)
	}
	records := []manager.RunRecord{{TaskID: "a", Archive: dstA}, {TaskID: "b", Archive: dstB}, {TaskID: "old", Archive: "local"}}
	raw, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "history.json"), raw)
	return path, old
}
