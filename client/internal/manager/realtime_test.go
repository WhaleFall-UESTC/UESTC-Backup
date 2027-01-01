package manager

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

// fakeSource 顶替 fsnotify：Add 幂等，没加过的目录 Remove 报错，事件和错误由测试往 channel 里塞
type fakeSource struct {
	events  chan fsnotify.Event
	errorCh chan error
	dirs    map[string]bool
	fail    map[string]bool
}

func newFakeSource() *fakeSource {
	return &fakeSource{events: make(chan fsnotify.Event, 256), errorCh: make(chan error, 1),
		dirs: map[string]bool{}, fail: map[string]bool{}}
}

func (f *fakeSource) Add(dir string) error {
	if f.fail[dir] {
		return &os.PathError{Op: "add", Path: dir, Err: fs.ErrNotExist}
	}
	f.dirs[dir] = true
	return nil
}

func (f *fakeSource) Remove(dir string) error {
	if !f.dirs[dir] {
		return fsnotify.ErrNonExistentWatch
	}
	delete(f.dirs, dir)
	return nil
}

func (f *fakeSource) Events() <-chan fsnotify.Event { return f.events }
func (f *fakeSource) Errors() <-chan error          { return f.errorCh }
func (f *fakeSource) Close() error                  { return nil }

// realtimeFixture 把一条开了实时的任务接上假事件源和假时钟。event 发事件并立刻跑一个 tick 把它收进来，pass 拨快时钟再跑一个 tick。
// root 是解掉符号链接后真正被监视的目录，Windows 的临时目录常是 8.3 短名，和任务里的路径不一样
type realtimeFixture struct {
	t      *testing.T
	s      *Scheduler
	w      Workspace
	source *fakeSource
	task   tasks.Task
	root   string
	clock  time.Time
}

func realtimeTask(t *testing.T, tweak func(*tasks.Task)) tasks.Task {
	t.Helper()
	task := tasks.Task{Name: "notes", Source: flatSource(t, 1), Destination: t.TempDir(), TargetKind: tasks.TargetLocal,
		Algorithm: "none", Realtime: true}
	if tweak != nil {
		tweak(&task)
	}
	return task
}

func newRealtimeFixture(t *testing.T, w Workspace, task tasks.Task) *realtimeFixture {
	t.Helper()
	useTempConfig(t)
	if err := w.AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := w.ListTasks()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListTasks() = %+v, %v, want the one task", list, err)
	}
	root, err := filepath.EvalSymlinks(list[0].Source)
	if err != nil {
		t.Fatal(err)
	}
	f := &realtimeFixture{t: t, w: w, source: newFakeSource(), task: list[0], root: root, clock: time.Now()}
	f.s = NewScheduler(&RemoteSession{workspace: w})
	f.s.source = f.source
	f.s.now = func() time.Time { return f.clock }
	return f
}

func (f *realtimeFixture) unlock() {
	f.t.Helper()
	id, err := f.s.StartBackup(f.task.Name, "fixture password")
	if err != nil || waitState(f.t, id).State != StateDone {
		f.t.Fatalf("manual backup = %q, %v", id, err)
	}
}

func (f *realtimeFixture) tick() {
	f.t.Helper()
	if err := f.s.tick(); err != nil {
		f.t.Fatal(err)
	}
	for _, snap := range f.w.Snapshots() {
		waitState(f.t, snap.ID)
	}
}

// pass 让假时钟走过 d 再跑一个 tick，返回至今结束的实时备份次数
func (f *realtimeFixture) pass(d time.Duration) int {
	f.t.Helper()
	f.clock = f.clock.Add(d)
	f.tick()
	records, err := f.w.ListHistory()
	if err != nil {
		f.t.Fatal(err)
	}
	n := 0
	for _, r := range records {
		if r.Trigger == "realtime" {
			n++
		}
	}
	return n
}

func (f *realtimeFixture) event(rel string, op fsnotify.Op) {
	f.t.Helper()
	f.source.events <- fsnotify.Event{Name: filepath.Join(f.root, rel), Op: op}
	f.tick()
}

func TestRealtimeWaitsForQuiet(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeQuiet - time.Second); got != 0 {
		t.Fatalf("realtime runs before the quiet window = %d, want 0", got)
	}
	if got := f.pass(time.Second); got != 1 {
		t.Fatalf("realtime runs after 10 quiet seconds = %d, want 1", got)
	}
	// 两次实时备份之间至少隔一分钟
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs inside the minimum gap = %d, want 1", got)
	}
	if got := f.pass(realtimeGap - realtimeQuiet); got != 2 {
		t.Fatalf("realtime runs after the minimum gap = %d, want 2", got)
	}
	records, err := ListHistory()
	if err != nil || records[0].Trigger != "realtime" || records[0].State != StateDone {
		t.Fatalf("history = %+v, %v, want a finished realtime run first", records, err)
	}
	store, err := repository.OpenLocal(f.task.Destination)
	if err != nil {
		t.Fatal(err)
	}
	if versions, err := store.ListVersions(t.Context()); err != nil || len(versions) != 3 {
		t.Fatalf("ListVersions() = %v, %v, want manual plus two realtime versions", versions, err)
	}
	checkScheduleFiles(t)
}

func TestRealtimeBackupDuringContinuousChanges(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.event("f0000.txt", fsnotify.Write)
	for i := 1; i < 12; i++ {
		f.event("f0000.txt", fsnotify.Write)
		if got := f.pass(5 * time.Second); got != 0 {
			t.Fatalf("realtime runs %d seconds into continuous changes = %d, want 0", 5*i, got)
		}
	}
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(5 * time.Second); got != 1 {
		t.Fatalf("realtime runs after 60 seconds of continuous changes = %d, want 1", got)
	}
}

func TestRealtimeWaitsForRunningJob(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	release := make(chan struct{})
	active, err := start(jobSpec{kind: KindVerify, archive: "busy"}, func(ctx context.Context, _ func(backup.Progress)) (*Result, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return &Result{}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	f.source.events <- fsnotify.Event{Name: filepath.Join(f.root, "f0000.txt"), Op: fsnotify.Write}
	f.clock = f.clock.Add(realtimeQuiet)
	before := len(f.w.Snapshots())
	if err := f.s.tick(); err != nil {
		t.Fatal(err)
	}
	if len(f.w.Snapshots()) != before {
		t.Fatal("a realtime backup started while another job was running")
	}
	close(release)
	waitState(t, active)
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs after the blocking job finished = %d, want 1", got)
	}
}

func TestRealtimeLockedUntilManualBackup(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, func(task *tasks.Task) {
		task.Schedule = &tasks.Schedule{Interval: "hour"}
	}))
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeMaxWait + time.Second); got != 0 || !f.s.Locked(f.task) {
		t.Fatalf("locked task ran %d realtime backups, locked = %v", got, f.s.Locked(f.task))
	}
	f.unlock()
	if f.s.Locked(f.task) {
		t.Fatal("manual backup did not unlock the task")
	}
	if got := f.pass(time.Second); got != 1 {
		t.Fatalf("realtime runs after unlocking = %d, want the pending change backed up", got)
	}
	// 定时备份用的是同一份口令
	f.clock = time.UnixMilli(f.task.Schedule.NextRun)
	f.tick()
	records, err := ListHistory()
	if err != nil || len(records) != 3 || records[0].Trigger != "scheduled" || records[0].State != StateDone {
		t.Fatalf("history = %+v, %v, want a finished scheduled run first", records, err)
	}
	checkScheduleFiles(t)
}

func TestScheduledAndRealtimeStartOneJobPerTick(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, func(task *tasks.Task) {
		task.Schedule = &tasks.Schedule{Interval: "hour"}
	}))
	f.unlock()
	f.clock = time.UnixMilli(f.task.Schedule.NextRun)
	before := len(f.w.Snapshots())
	f.event("f0000.txt", fsnotify.Write)
	if len(f.w.Snapshots()) != before+1 {
		t.Fatalf("a tick with both plans due started %d jobs, want one", len(f.w.Snapshots())-before)
	}
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs after the scheduled one = %d, want 1", got)
	}
	records, err := ListHistory()
	if err != nil || records[0].Trigger != "realtime" || records[1].Trigger != "scheduled" {
		t.Fatalf("history = %+v, %v, want scheduled then realtime", records, err)
	}
}

func TestRealtimeSkipsExcludedPaths(t *testing.T) {
	filter := &backup.Filter{ExcludeDirs: []string{"node_modules", "build"}, ExcludeFiles: []string{"*.log"}}
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, func(task *tasks.Task) { task.Filter = filter }))
	node := filepath.Join(f.root, "node_modules")
	if err := os.MkdirAll(node, 0o700); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if f.source.dirs[node] || !f.source.dirs[f.root] {
		t.Fatalf("watched dirs = %v, want the source without the excluded directory", f.source.dirs)
	}
	f.unlock()
	build := filepath.Join(f.root, "build")
	if err := os.Mkdir(build, 0o700); err != nil {
		t.Fatal(err)
	}
	f.event("build", fsnotify.Create)
	f.event(filepath.Join("node_modules", "x.js"), fsnotify.Write)
	f.event("f0000.log", fsnotify.Write)
	if got := f.pass(realtimeMaxWait); got != 0 || f.source.dirs[build] {
		t.Fatalf("excluded changes ran %d backups, build watched = %v", got, f.source.dirs[build])
	}
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs for an included change = %d, want 1", got)
	}
}

func TestRealtimeFollowsNewAndRemovedDirectories(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("source directory is not watched")
	}
	fresh := filepath.Join(f.root, "fresh")
	if err := os.MkdirAll(filepath.Join(fresh, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.event("fresh", fsnotify.Create)
	for _, dir := range []string{fresh, filepath.Join(fresh, "sub")} {
		if !f.source.dirs[dir] {
			t.Fatalf("new directory %s is not watched", dir)
		}
	}
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs for a new directory = %d, want 1", got)
	}
	f.event("fresh", fsnotify.Remove)
	for dir := range f.source.dirs {
		if strings.HasPrefix(dir, fresh) {
			t.Fatalf("removed directory %s is still watched", dir)
		}
	}
}

func TestRealtimeFailureIsNotRetried(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.s.remote.passwords[targetForSchedule(f.task)] = "wrong fixture password"
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs with a wrong password = %d, want one failed attempt", got)
	}
	records, err := ListHistory()
	if err != nil || records[0].Trigger != "realtime" || records[0].State != StateFailed || records[0].Code != int(errs.WrongPassword) {
		t.Fatalf("history = %+v, %v, want a failed realtime run with the wrong password code", records, err)
	}
	if !f.s.Locked(f.task) {
		t.Fatal("wrong password left the task unlocked")
	}
	if got := f.pass(2 * realtimeGap); got != 1 {
		t.Fatalf("failed realtime backup was retried: %d runs", got)
	}
}

func TestRealtimeOverwritesArchive(t *testing.T) {
	archive := sampleTask(t, "archive")
	archive.Realtime = true
	f := newRealtimeFixture(t, Workspace{}, archive)
	// 明文归档不需要口令，不用先手动备份解锁
	if locked, _ := f.s.CredentialStatus(Workspace{}, f.task); locked {
		t.Fatal("plain archive task reported locked")
	}
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime archive runs = %d, want 1", got)
	}
	if err := os.WriteFile(filepath.Join(f.root, "late.txt"), []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.event("late.txt", fsnotify.Write)
	if got := f.pass(realtimeGap); got != 2 {
		t.Fatalf("realtime archive runs = %d, want the archive overwritten by a second run", got)
	}
	records, err := BrowseArchive(f.task.Destination, "")
	if err != nil || len(records) != 1 || records[0].Path != "late.txt" {
		t.Fatalf("BrowseArchive() = %+v, %v, want only the file written after the first run", records, err)
	}
	// 源目录没了：实时备份失败也留一条记录，不重试
	if err := os.RemoveAll(f.root); err != nil {
		t.Fatal(err)
	}
	f.event("late.txt", fsnotify.Write)
	if got := f.pass(realtimeGap); got != 3 {
		t.Fatalf("realtime archive runs = %d, want one failed attempt", got)
	}
	history, err := ListHistory()
	if err != nil || history[0].State != StateFailed {
		t.Fatalf("history = %+v, %v, want a failed run first", history, err)
	}
}

func TestRealtimeRetriesWatchAfterSourceReturns(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.source.fail[f.root] = true
	err := f.s.tick()
	if err == nil || !strings.Contains(err.Error(), f.task.Name) {
		t.Fatalf("watch failure = %v, want the task name in the error", err)
	}
	if len(f.source.dirs) != 0 {
		t.Fatalf("watched dirs = %v, want none while the source is unavailable", f.source.dirs)
	}
	delete(f.source.fail, f.root)
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("watch was not rebuilt after the source came back")
	}
	// 建立失败那一轮按有变化处理，恢复后备一次
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs after the watch recovered = %d, want 1", got)
	}
}

// 源目录自己被删或移动硬盘拔掉：收到 Remove 事件后监视清空，目录回来之前每秒重试并报错，回来后重建
func TestRealtimeRetriesWatchAfterSourceRemoved(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.tick()
	f.source.fail[f.root] = true
	f.source.events <- fsnotify.Event{Name: f.root, Op: fsnotify.Remove}
	if err := f.s.tick(); err != nil || len(f.source.dirs) != 0 {
		t.Fatalf("tick after the source vanished = %v, dirs %v, want no error and no watches", err, f.source.dirs)
	}
	if err := f.s.tick(); err == nil || !strings.Contains(err.Error(), f.task.Name) {
		t.Fatalf("tick while the source is gone = %v, want a watch error", err)
	}
	delete(f.source.fail, f.root)
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("watch was not rebuilt after the source came back")
	}
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs after the source came back = %d, want 1", got)
	}
}

// 监视器溢出只按有变化处理，监视留着也不报错；别的错误清掉监视集合下个 tick 重建，并报给界面
func TestRealtimeWatcherError(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	f.tick()
	f.source.errorCh <- fsnotify.ErrEventOverflow
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("overflow dropped the watches")
	}
	if got := f.pass(realtimeQuiet); got != 1 {
		t.Fatalf("realtime runs after overflow = %d, want 1", got)
	}
	f.source.errorCh <- errors.New("watcher broke")
	if err := f.s.tick(); err == nil || err.Error() != "watcher broke" || len(f.source.dirs) != 0 {
		t.Fatalf("tick after a watcher error = %v, dirs %v, want the error reported and no watches", err, f.source.dirs)
	}
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("watches were not rebuilt after a watcher error")
	}
}

func TestRealtimeFollowsAccount(t *testing.T) {
	owner := Workspace{target: "https://example.org/repos/alice"}
	f := newRealtimeFixture(t, owner, realtimeTask(t, nil))
	f.unlock()
	f.tick()
	if !f.source.dirs[f.root] {
		t.Fatal("source directory is not watched")
	}
	remote := f.s.remote
	if err := remote.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	remote.workspace = Workspace{target: "https://example.org/repos/bob"}
	f.tick()
	if len(f.source.dirs) != 0 {
		t.Fatalf("switching account kept watches: %v", f.source.dirs)
	}
	f.event("f0000.txt", fsnotify.Write)
	if got := f.pass(realtimeMaxWait); got != 0 || HasRunning() {
		t.Fatalf("another account ran %d realtime backups, running = %v", got, HasRunning())
	}
}

func TestRealtimeSmoke(t *testing.T) {
	f := newRealtimeFixture(t, Workspace{}, realtimeTask(t, nil))
	f.unlock()
	// 换回真时钟和真监视器，事件走真实的 10 秒去抖
	f.s.now = time.Now
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.s.Run(ctx, func(_ Workspace, err error) { t.Errorf("schedule error: %v", err) })
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	// 第一个 tick 就把监视建起来；真实事件走真实的 10 秒去抖
	time.Sleep(time.Second)
	if err := os.WriteFile(filepath.Join(f.root, "late.txt"), []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		records, err := ListHistory()
		if err != nil {
			t.Fatal(err)
		}
		if len(records) >= 2 && records[0].Trigger == "realtime" && records[0].State == StateDone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("real file change did not produce a backup run: %+v", records)
		}
		time.Sleep(200 * time.Millisecond)
	}
	store, err := repository.OpenLocal(f.task.Destination)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := store.ListVersions(t.Context())
	if err != nil || len(versions) != 2 {
		t.Fatalf("ListVersions() = %v, %v, want two versions", versions, err)
	}
	files, err := backup.BrowseRepository(t.Context(), store, versions[0].ID, "fixture password")
	if err != nil || len(files) != 2 {
		t.Fatalf("BrowseRepository() = %+v, %v, want the edited file in the newest version", files, err)
	}
	// 循环退出时监视器关闭、监视清空，下次循环从头建
	cancel()
	<-done
	if f.s.source != nil || len(f.s.watches) != 0 || len(f.s.refs) != 0 {
		t.Fatalf("watches survived the scheduler loop: source %v, watches %v, refs %v", f.s.source, f.s.watches, f.s.refs)
	}
}
