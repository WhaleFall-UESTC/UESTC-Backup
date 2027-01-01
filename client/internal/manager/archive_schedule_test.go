package manager

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"client/internal/backup"
	"client/internal/tasks"
)

func TestArchiveScheduleOverwrites(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "archive")
	task.Source = flatSource(t, 1)
	task.Schedule = &tasks.Schedule{Interval: "hour"}
	task.Realtime = true
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	now := time.UnixMilli(task.Schedule.NextRun)
	s := NewScheduler(&RemoteSession{})
	s.now = func() time.Time { return now }
	s.changed(task.ID, now.Add(-realtimeQuiet))
	if s.Locked(task) {
		t.Fatal("明文归档需要解锁")
	}
	if snap := runDueSchedule(t, s); snap.State != StateDone {
		t.Fatalf("首次定时备份 = %+v, want success", snap)
	}
	assertBackupTrigger(t, 1, "scheduled")

	if err := os.WriteFile(filepath.Join(task.Source, "f0000.txt"), []byte("最新内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	if snap := runDueSchedule(t, s); snap.State != StateDone {
		t.Fatalf("实时备份 = %+v, want success", snap)
	}
	assertBackupTrigger(t, 2, "realtime")
	list, err = ListTasks()
	if err != nil || list[0].Schedule.NextRun != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("ListTasks() = %+v, %v, want next run in one hour", list, err)
	}

	if err := os.RemoveAll(task.Source); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if snap := runDueSchedule(t, s); snap.State != StateFailed {
		t.Fatalf("源目录丢失后的定时备份 = %+v, want failure", snap)
	}
	assertLatestArchive(t, task.Destination)

	task.Schedule = nil
	task.Realtime = false
	if err := os.Mkdir(task.Source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveTask(task.Name, task); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	before := len(Snapshots())
	if err := s.tick(); err != nil || len(Snapshots()) != before {
		t.Fatalf("停用计划后的 tick() = %v, want no backup", err)
	}
}

func assertBackupTrigger(t *testing.T, count int, trigger string) {
	t.Helper()
	records, err := ListHistory()
	if err != nil || len(records) != count || records[0].Trigger != trigger {
		t.Fatalf("ListHistory() = %+v, %v, want %d records and latest trigger %q", records, err, count, trigger)
	}
}

func assertLatestArchive(t *testing.T, archive string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(archive))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(archive) {
		t.Fatalf("ReadDir() = %v, %v, want one archive", entries, err)
	}
	dst := t.TempDir()
	if _, err := backup.Unpack(t.Context(), archive, dst, "", backup.UnpackOptions{}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "f0000.txt"))
	if err != nil || string(got) != "最新内容" {
		t.Fatalf("ReadFile() = %q, %v, want latest successful backup", got, err)
	}
}

func TestEncryptedArchiveScheduleUsesSavedCredential(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "encrypted-archive")
	task.Source = flatSource(t, 1)
	task.Schedule = &tasks.Schedule{Interval: "day"}
	task.Encrypted = true
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	list, err := ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	task = list[0]
	s := NewScheduler(&RemoteSession{})
	s.credentials = testScheduleCredentials{}
	s.now = func() time.Time { return time.UnixMilli(task.Schedule.NextRun) }
	assertScheduleBlocked(t, s, task)
	const password = "fixture password"
	id, err := s.StartBackupWithCredential(task.ID, password)
	if err != nil || waitState(t, id).State != StateDone {
		t.Fatalf("StartBackupWithCredential() = %q, %v, want success", id, err)
	}

	restarted := NewScheduler(&RemoteSession{})
	restarted.credentials = s.credentials
	restarted.now = s.now
	if locked, saved := restarted.CredentialStatus(Workspace{}, task); locked || !saved {
		t.Fatalf("CredentialStatus() = %v, %v, want unlocked and saved", locked, saved)
	}
	if snap := runDueSchedule(t, restarted); snap.State != StateDone {
		t.Fatalf("定时加密备份 = %+v, want success", snap)
	}
	if err := backup.Verify(t.Context(), task.Destination, password, backup.VerifyOptions{}); err != nil {
		t.Fatalf("Verify() = %v, want success", err)
	}

	task.Encrypted = false
	if err := restarted.SaveTask(Workspace{}, task.Name, task); err != nil {
		t.Fatal(err)
	}
	task.Encrypted = true
	if err := restarted.SaveTask(Workspace{}, task.Name, task); err != nil {
		t.Fatal(err)
	}
	restarted.now = func() time.Time { return s.now().Add(24 * time.Hour) }
	assertScheduleBlocked(t, restarted, task)
}
