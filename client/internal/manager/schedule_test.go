package manager

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"client/internal/backup"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestScheduleSettings(t *testing.T) {
	useTempConfig(t)
	for _, tc := range []struct {
		unit string
		wait time.Duration
	}{{"hour", time.Hour}, {"day", 24 * time.Hour}, {"week", 7 * 24 * time.Hour}} {
		task := tasks.Task{Name: tc.unit, Source: t.TempDir(), Destination: t.TempDir(),
			TargetKind: tasks.TargetLocal, Algorithm: "none", Schedule: &tasks.Schedule{Interval: tc.unit}}
		first := time.Now()
		if err := AddTask(task); err != nil {
			t.Fatal(err)
		}
		path, _ := TasksPath()
		list, err := tasks.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		saved := list[tasks.Find(list, task.Name)]
		next := time.UnixMilli(saved.Schedule.NextRun)
		if next.Before(first.Add(tc.wait).Truncate(time.Millisecond)) || next.After(time.Now().Add(tc.wait)) {
			t.Fatalf("next %s run = %s, want about %s", tc.unit, next, first.Add(tc.wait))
		}
		task.Name += "-edited"
		if err := SaveTask(saved.Name, task); err != nil {
			t.Fatal(err)
		}
		list, err = ListTasks()
		if err != nil || list[tasks.Find(list, task.Name)].Schedule.NextRun != saved.Schedule.NextRun {
			t.Fatalf("editing moved the next run: %v, %v", list, err)
		}
	}
	archive := sampleTask(t, "archive")
	archive.Schedule = &tasks.Schedule{Interval: "hour"}
	if err := AddTask(archive); err == nil {
		t.Fatal("AddTask accepted a schedule for an archive")
	}
}

func (s *Scheduler) tick() error {
	return s.runDue(s.remote.scheduleSession())
}

func TestScheduleCatchup(t *testing.T) {
	useTempConfig(t)
	src, dst := flatSource(t, 1), t.TempDir()
	task := tasks.Task{Name: "incremental", Source: src, Destination: dst, TargetKind: tasks.TargetLocal,
		Algorithm: "none", Schedule: &tasks.Schedule{Interval: "hour"}}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	due := time.UnixMilli(list[0].Schedule.NextRun)
	now := due.Add(3*time.Hour + time.Minute)
	scheduler := NewScheduler(&RemoteSession{})
	scheduler.now = func() time.Time { return now }
	t.Run("locked", func(t *testing.T) {
		if !scheduler.Locked(list[0]) {
			t.Fatal("new session unlocked a task without a password")
		}
		if err := scheduler.tick(); err != nil {
			t.Fatal(err)
		}
		if records, err := ListHistory(); err != nil || len(records) != 0 {
			t.Fatalf("locked schedule history = %v, %v, want no runs", records, err)
		}
	})
	id, err := scheduler.StartBackup(task.Name, "fixture password")
	if err != nil || waitState(t, id).State != StateDone {
		t.Fatalf("manual backup = %q, %v", id, err)
	}
	t.Run("busy", func(t *testing.T) {
		release := make(chan struct{})
		active, err := start(jobSpec{kind: KindBackup, taskID: list[0].ID}, func(ctx context.Context, _ func(backup.Progress)) (*Result, error) {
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
		defer close(release)
		if err := scheduler.tick(); err != nil {
			t.Fatal(err)
		}
		waiting, err := ListTasks()
		if err != nil || waiting[0].Schedule.NextRun != due.UnixMilli() {
			t.Fatalf("busy job consumed the pending run: %v, %v", waiting, err)
		}
		if err := Cancel(active); err != nil {
			t.Fatal(err)
		}
		waitState(t, active)
	})
	if err := scheduler.tick(); err != nil {
		t.Fatal(err)
	}
	snaps := Snapshots()
	if last := waitState(t, snaps[len(snaps)-1].ID); last.State != StateDone {
		t.Fatalf("catch-up snapshot = %+v, want success", last)
	}
	t.Run("one scheduled run", func(t *testing.T) {
		if err := scheduler.tick(); err != nil {
			t.Fatal(err)
		}
		records, err := ListHistory()
		if err != nil || len(records) != 3 || records[0].Trigger != "scheduled" || records[0].State != StateDone || records[2].Trigger != "manual" {
			t.Fatalf("history = %+v, %v", records, err)
		}
		store, err := repository.OpenLocal(dst)
		if err != nil {
			t.Fatal(err)
		}
		versions, err := store.ListVersions(t.Context())
		if err != nil || len(versions) != 2 {
			t.Fatalf("ListVersions() = %v, %v, want two versions", versions, err)
		}
		updated, err := ListTasks()
		if err != nil || updated[0].Schedule.NextRun != due.Add(4*time.Hour).UnixMilli() {
			t.Fatalf("catch-up changed the cadence: %v, %v", updated, err)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		task.Schedule = nil
		if err := SaveTask(task.Name, task); err != nil {
			t.Fatal(err)
		}
		now = now.Add(24 * time.Hour)
		if err := scheduler.tick(); err != nil {
			t.Fatal(err)
		}
		records, err := ListHistory()
		if err != nil || len(records) != 3 {
			t.Fatalf("disabled schedule ran: %v, %v", records, err)
		}
	})
	checkScheduleFiles(t)
}

func checkScheduleFiles(t *testing.T) {
	t.Helper()
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tasks.json", "history.json"} {
		content, err := os.ReadFile(filepath.Join(dir, "profiles", "guest", name))
		if err != nil || strings.Contains(string(content), "fixture password") {
			t.Fatalf("password was persisted or %s could not be read: %v", name, err)
		}
	}
}

func TestSchedulesFollowAccount(t *testing.T) {
	useTempConfig(t)
	owner := Workspace{target: "https://example.org/repos/alice"}
	remote := &RemoteSession{workspace: owner}
	scheduler := NewScheduler(remote)
	task := tasks.Task{Name: "notes", Source: flatSource(t, 1), Destination: t.TempDir(), TargetKind: tasks.TargetLocal,
		Algorithm: "none", Schedule: &tasks.Schedule{Interval: "hour"}}
	if err := owner.AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := owner.ListTasks()
	if err != nil || len(list) != 1 {
		t.Fatalf("owner.ListTasks() = %+v, %v", list, err)
	}
	saved := list[0]
	due := time.UnixMilli(saved.Schedule.NextRun)
	scheduler.now = func() time.Time { return due }
	id, err := scheduler.StartBackup(task.Name, "fixture password")
	if err != nil || waitState(t, id).State != StateDone || scheduler.Locked(saved) {
		t.Fatalf("manual backup = %q, %v, want unlocked", id, err)
	}
	if err := scheduler.tick(); err != nil {
		t.Fatal(err)
	}
	snaps := owner.Snapshots()
	if last := waitState(t, snaps[len(snaps)-1].ID); last.State != StateDone || last.ID == id {
		t.Fatalf("scheduled backup = %+v, want owner's new run", last)
	}
	checkScheduleLogout(t, scheduler, saved, due)
}

func checkScheduleLogout(t *testing.T, scheduler *Scheduler, saved tasks.Task, due time.Time) {
	t.Helper()
	remote := scheduler.remote
	owner := remote.Workspace()
	if err := remote.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !scheduler.Locked(saved) {
		t.Fatal("logout kept the old schedule password")
	}
	scheduler.now = func() time.Time { return due.Add(time.Hour) }
	if err := scheduler.tick(); err != nil || HasRunning() {
		t.Fatalf("guest tick() = %v, want no run", err)
	}
	remote.workspace = Workspace{target: "https://example.org/repos/bob"}
	if !scheduler.Locked(saved) || scheduler.tick() != nil || HasRunning() {
		t.Fatal("a second account inherited a schedule")
	}
	remote.workspace = owner
	if !scheduler.Locked(saved) {
		t.Fatal("login restored a previous session's schedule password")
	}
}
