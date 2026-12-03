package manager

import (
	"errors"
	"testing"

	"client/internal/errs"
)

func TestBrowseArchiveRejectsRunningJob(t *testing.T) {
	const id = "browse-busy"
	jobsMu.Lock()
	jobs[id] = &job{id: id, state: StateRunning}
	jobsMu.Unlock()
	t.Cleanup(func() {
		jobsMu.Lock()
		delete(jobs, id)
		jobsMu.Unlock()
	})

	_, err := BrowseArchive("missing.dbkp", "")
	var problem *errs.Error
	if !errors.As(err, &problem) || problem.Code != errs.JobBusy {
		t.Fatalf("BrowseArchive() error = %v, want JobBusy", err)
	}
}
