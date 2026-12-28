package manager

import (
	"reflect"
	"testing"
	"time"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

type testScheduleCredentials map[string]string

func (c testScheduleCredentials) read(key string) (string, error) { return c[key], nil }
func (c testScheduleCredentials) write(key, password string) error {
	c[key] = password
	return nil
}
func (c testScheduleCredentials) remove(key string) error {
	delete(c, key)
	return nil
}

func TestSavedScheduleCredential(t *testing.T) {
	useTempConfig(t)
	task := tasks.Task{Name: "saved", Source: flatSource(t, 1), Destination: t.TempDir(), TargetKind: tasks.TargetLocal,
		Algorithm: "none", Schedule: &tasks.Schedule{Interval: "hour"},
		Retention: repository.Retention{Mode: "count", Value: 2}}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	credentials := testScheduleCredentials{}
	restart := func(hours int) *Scheduler {
		s := NewScheduler(&RemoteSession{})
		s.credentials = credentials
		s.now = func() time.Time { return time.UnixMilli(task.Schedule.NextRun).Add(time.Duration(hours) * time.Hour) }
		return s
	}
	s := restart(0)
	run := func(save bool) {
		t.Helper()
		start := func() (string, error) { return s.StartBackup(task.Name, "fixture password") }
		if save {
			start = func() (string, error) { return s.StartBackupWithCredential(task.ID, "fixture password") }
		}
		id, err := start()
		if err != nil || waitState(t, id).State != StateDone {
			t.Fatalf("manual backup = %q, %v", id, err)
		}
	}
	run(false)
	if len(credentials) != 0 || !restart(0).Locked(task) {
		t.Fatal("default backup persisted a credential")
	}
	run(true)
	checkScheduleFiles(t)
	s = restart(0)
	if locked, saved := s.CredentialStatus(Workspace{}, task); locked || !saved {
		t.Fatal("saved credential was unavailable after restart")
	}
	if got := runDueSchedule(t, s); got.State != StateDone {
		t.Fatalf("scheduled backup = %+v", got)
	}
	t.Run("restorable", func(t *testing.T) {
		store, err := repository.OpenLocal(task.Destination)
		if err != nil {
			t.Fatal(err)
		}
		versions, err := store.ListVersions(t.Context())
		if err != nil || len(versions) != 2 {
			t.Fatalf("ListVersions() = %v, %v, want two versions", versions, err)
		}
		restored, err := backup.RestoreRepository(t.Context(), store, versions[0].ID, t.TempDir(), backup.RepositoryRestoreOptions{Password: "fixture password"})
		if err != nil || restored.Restored != 1 {
			t.Fatalf("RestoreRepository() = %+v, %v, want one file", restored, err)
		}
	})

	s = restart(1)
	t.Run("missing or invalid", func(t *testing.T) {
		key := credentialKey(Workspace{}, task)
		delete(credentials, key)
		assertScheduleBlocked(t, s, task)
		store, err := repository.OpenLocal(task.Destination)
		if err != nil {
			t.Fatal(err)
		}
		before, err := store.ListVersions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		credentials[key] = "invalid fixture password"
		if snap := runDueSchedule(t, s); snap.State != StateFailed || snap.Result.Code != int(errs.WrongPassword) {
			t.Fatalf("scheduled job = %+v, want wrong password", snap)
		}
		assertScheduleBlocked(t, s, task)
		if got, err := store.ListVersions(t.Context()); err != nil || !reflect.DeepEqual(got, before) {
			t.Fatalf("invalid credential changed versions: %v, %v", got, err)
		}
	})
	run(true)
	if err := s.RevokeCredential(task.ID); err != nil {
		t.Fatal(err)
	}
	assertScheduleBlocked(t, s, task)
	assertScheduleBlocked(t, restart(3), task)
	run(true)
	s = restart(3)
	if last := runDueSchedule(t, s); last.State != StateDone {
		t.Fatalf("scheduled backup after reauthorization = %+v", last)
	}
	checkScheduleFiles(t)
}

func TestScheduleCredentialDiscard(t *testing.T) {
	useTempConfig(t)
	task := tasks.Task{Name: "saved", Source: flatSource(t, 1), Destination: t.TempDir(), TargetKind: tasks.TargetLocal,
		Algorithm: "none", Schedule: &tasks.Schedule{Interval: "hour"}}
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	key := credentialKey(Workspace{}, task)
	credentials := testScheduleCredentials{key: "fixture password"}
	s := NewScheduler(&RemoteSession{})
	s.credentials = credentials
	task.Name = "renamed"
	if err := s.SaveTask(Workspace{}, "saved", task); err != nil || credentials[key] == "" {
		t.Fatalf("rename lost authorization: %v", err)
	}
	other := task
	other.Destination = t.TempDir()
	if err := s.SaveTask(Workspace{}, task.Name, other); err != nil || credentials[key] != "" {
		t.Fatalf("changing repository kept the old authorization: %v", err)
	}
	key = credentialKey(Workspace{}, other)
	credentials[key] = "fixture password"
	if err := s.DeleteTask(other.Name, false); err != nil || credentials[key] != "" {
		t.Fatalf("deleting task kept its authorization: %v", err)
	}
}

func TestSavedScheduleCredentialFollowsWorkspace(t *testing.T) {
	useTempConfig(t)
	owner := Workspace{target: "https://example.org/repos/alice"}
	other := Workspace{target: "https://example.org/repos/bob"}
	task := tasks.Task{Name: "saved", Source: flatSource(t, 1), Destination: t.TempDir(), TargetKind: tasks.TargetLocal,
		Algorithm: "none", Schedule: &tasks.Schedule{Interval: "hour"}}
	if err := owner.AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := owner.ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	// 即使迁移数据被复制，两个空间的相同任务仍使用独立凭据
	otherPath, err := other.TasksPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveTasks(otherPath, list); err != nil {
		t.Fatal(err)
	}
	r := &RemoteSession{workspace: owner}
	s := NewScheduler(r)
	credentials := testScheduleCredentials{}
	s.credentials = credentials
	id, err := s.StartBackupWithCredential(task.ID, "fixture password")
	if err != nil || waitState(t, id).State != StateDone {
		t.Fatalf("authorized backup = %q, %v", id, err)
	}
	r.clear()
	r.workspace = other
	s.now = func() time.Time { return time.UnixMilli(task.Schedule.NextRun) }
	assertScheduleBlocked(t, s, task)
	if err := s.RevokeCredential(task.ID); err != nil {
		t.Fatal(err)
	}
	r.clear()
	r.workspace = owner
	s = NewScheduler(r)
	s.credentials = credentials
	s.now = func() time.Time { return time.UnixMilli(task.Schedule.NextRun) }
	if locked, saved := s.CredentialStatus(owner, task); locked || !saved {
		t.Fatal("owner could not recover its authorization")
	}
	if got := runDueSchedule(t, s); got.State != StateDone {
		t.Fatalf("owner scheduled backup = %+v", got)
	}
}

func runDueSchedule(t *testing.T, s *Scheduler) Snapshot {
	t.Helper()
	before := len(s.remote.Workspace().Snapshots())
	if err := s.tick(); err != nil {
		t.Fatal(err)
	}
	snaps := s.remote.Workspace().Snapshots()
	if len(snaps) != before+1 {
		t.Fatalf("scheduled jobs = %d, want one", len(snaps)-before)
	}
	return waitState(t, snaps[len(snaps)-1].ID)
}

func assertScheduleBlocked(t *testing.T, s *Scheduler, task tasks.Task) {
	t.Helper()
	before := len(s.remote.Workspace().Snapshots())
	if err := s.tick(); err != nil {
		t.Fatal(err)
	}
	if !s.Locked(task) || len(s.remote.Workspace().Snapshots()) != before {
		t.Fatal("locked schedule started a job")
	}
}
