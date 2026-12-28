package manager

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"client/internal/backup"
)

func TestJobStaysWithOwnerAfterLogout(t *testing.T) {
	useTempConfig(t)
	owner := Workspace{target: "https://example.org/repos/alice"}
	session := RemoteSession{workspace: owner}
	release := make(chan struct{})
	spec := jobSpec{workspace: session.Workspace(), kind: KindBackup, taskID: "private", task: "notes"}
	id, err := start(spec, func(ctx context.Context, _ func(backup.Progress)) (*Result, error) {
		select {
		case <-release:
			return &Result{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Logout(t.Context()); err != nil {
		t.Error(err)
	}
	guest := session.Workspace()
	running := func(s Snapshot) bool { return s.ID == id && s.State == StateRunning }
	if !slices.ContainsFunc(owner.Snapshots(), running) || slices.ContainsFunc(guest.Snapshots(), running) {
		t.Error("running job must be visible only to the original owner")
	}
	if err := guest.Cancel(id); err == nil {
		t.Errorf("guest.Cancel(%s) = nil, want error", id)
	}
	close(release)
	if s := waitState(t, id); s.State != StateDone || !owner.Owns(s) || guest.Owns(s) {
		t.Fatalf("finished snapshot = %+v, want success for original owner only", s)
	}
	if runs, err := owner.ListHistory(); err != nil || len(runs) != 1 || runs[0].TaskID != spec.taskID {
		t.Errorf("owner.ListHistory() = %+v, %v, want owner's task", runs, err)
	}
	if runs, err := guest.ListHistory(); err != nil || len(runs) != 0 {
		t.Errorf("guest.ListHistory() = %+v, %v, want empty", runs, err)
	}
}

func TestOldRepositoryDoesNotExpireNewSession(t *testing.T) {
	owner := Workspace{target: "https://example.org/repos/alice"}
	session := RemoteSession{client: &http.Client{}, workspace: owner, targets: []string{owner.target}, token: "initial"}
	repo, err := session.OpenRemote(owner.target)
	if err != nil {
		t.Fatal(err)
	}
	session.token = "renewed"
	repo.OnUnauthorized()
	if session.Workspace() != owner {
		t.Fatal("a late response signed out the new session")
	}
}
