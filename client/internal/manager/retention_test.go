package manager

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

func TestRetentionOnlyAfterCompleteBackup(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	latest := strings.Repeat("1", 32)
	old := strings.Repeat("2", 32)
	now := time.Now()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, r.Method+" "+r.RequestURI)
		if r.ContentLength != 0 || r.Header.Get("Authorization") != "Bearer session" {
			t.Error("unexpected request body or session")
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode([]repository.VersionInfo{
				{ID: repository.VersionID(latest), CreatedAt: now},
				{ID: repository.VersionID(old), CreatedAt: now.Add(-48 * time.Hour)},
			})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	store := repository.NewRemote(srv.Client(), srv.URL+"/repos/test", "session")
	policy := repository.Retention{Mode: "days", Value: 1}
	ctx := t.Context()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		ctx    context.Context
		result Result
		err    error
	}{
		{cancelled, Result{}, nil},
		{ctx, Result{}, context.Canceled},
		{ctx, Result{}, errors.New("upload failed")},
		{ctx, Result{Skipped: 1}, nil},
		{ctx, Result{Skips: []SkipInfo{{Path: "notes.txt"}}}, nil},
		{ctx, Result{Code: int(errs.PartialBackup)}, nil},
	} {
		tc.result.applyRetention(tc.ctx, store, policy, "secret", tc.err)
	}
	var all Result
	all.applyRetention(ctx, store, repository.Retention{}, "secret", nil)
	mu.Lock()
	before := len(requests)
	mu.Unlock()
	if before != 0 {
		t.Fatal("retention ran for a cancelled, failed, incomplete or keep-all backup")
	}
	result := Result{Excluded: []string{"草稿.tmp"}}
	result.applyRetention(ctx, store, policy, "secret", nil)
	mu.Lock()
	defer mu.Unlock()
	want := []string{"GET /repos/test/versions", "DELETE /repos/test/versions/" + old}
	if !slices.Equal(requests, want) || result.ExpiredVersions != 1 || result.RetentionWarning != "" {
		t.Fatalf("applyRetention() = %v, %+v, want %v", requests, result, want)
	}
}

func TestRetentionRemoteWarning(t *testing.T) {
	now := time.Now()
	first := repository.VersionInfo{ID: repository.VersionID(strings.Repeat("a", 32)), CreatedAt: now}
	last := repository.VersionInfo{ID: repository.VersionID(strings.Repeat("b", 32)), CreatedAt: now.Add(time.Hour)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /versions", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]repository.VersionInfo{first, last})
	})
	mux.HandleFunc("DELETE /versions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != string(first.ID) {
			t.Error("attempted to delete the newest version")
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	store := repository.NewRemote(srv.Client(), srv.URL, "session")
	result := Result{Files: 1}
	result.applyRetention(t.Context(), store, repository.Retention{Mode: "count", Value: 1}, "secret", nil)
	if result.Code != 0 || result.ExpiredVersions != 0 || !strings.Contains(result.RetentionWarning, "不支持删除") {
		t.Fatalf("applyRetention() = %+v, want backup success with warning", result)
	}
}

func TestRetentionSavedTask(t *testing.T) {
	useTempConfig(t)
	task := sampleTask(t, "retention")
	task.TargetKind, task.Destination = tasks.TargetLocal, t.TempDir()
	if err := AddTask(task); err != nil {
		t.Fatal(err)
	}
	run := func(password string) Snapshot {
		t.Helper()
		id, err := StartBackup(task.Name, password)
		if err != nil {
			t.Fatal(err)
		}
		return waitState(t, id)
	}
	for _, value := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(task.Source, "note"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if s := run("pw"); s.State != StateDone || s.Result.ExpiredVersions != 0 {
			t.Fatalf("keep all = %+v", s)
		}
	}
	task.Retention = repository.Retention{Mode: "count", Value: 2}
	if err := SaveTask(task.Name, task); err != nil {
		t.Fatal(err)
	}
	if s := run("wrong"); s.State != StateFailed {
		t.Fatal("wrong password did not fail")
	}
	if s := run("pw"); s.State != StateDone || s.Result.ExpiredVersions != 2 || s.Result.RetentionWarning != "" {
		t.Fatalf("retention result = %+v, want two deletions", s.Result)
	}
	checkRetainedVersions(t, task.Destination)
}

func checkRetainedVersions(t *testing.T, path string) {
	t.Helper()
	local, err := repository.OpenLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	list, err := local.ListVersions(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("ListVersions() = %v, %v, want two versions", list, err)
	}
	for _, v := range list {
		dst := t.TempDir()
		job, err := StartRepositoryRestore(path, v.ID, RepositoryRestoreOptions{Dst: dst, Password: "pw"})
		if err != nil || waitState(t, job).State != StateDone {
			t.Fatalf("StartRepositoryRestore(%s) failed: %v", v.ID, err)
		}
		if data, err := os.ReadFile(filepath.Join(dst, "note")); err != nil || string(data) != "c" {
			t.Fatalf("retained note = %q, %v, want c", data, err)
		}
	}
}
