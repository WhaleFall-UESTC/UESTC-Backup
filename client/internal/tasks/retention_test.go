package tasks

import (
	"errors"
	"path/filepath"
	"testing"

	"client/internal/errs"
	"client/internal/repository"
)

func TestTaskRetention(t *testing.T) {
	task := Task{Name: "notes", Source: t.TempDir(), Destination: t.TempDir(), TargetKind: TargetLocal}
	list, err := Add(nil, task)
	if err != nil || list[0].Retention != (repository.Retention{}) {
		t.Fatalf("Add() = %v, %v, want default retention", list, err)
	}
	path := filepath.Join(t.TempDir(), "tasks.json")
	for _, kind := range []TargetKind{TargetLocal, TargetRemote} {
		task.TargetKind = kind
		task.Retention = repository.Retention{Mode: "days", Value: 7}
		list, err = Update(list, task.Name, task)
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(path, list); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || len(got) != 1 || got[0].Retention != task.Retention {
			t.Fatalf("Load() = %v, %v, want %+v", got, err, task.Retention)
		}
		task.Retention.Value = 0
		if _, err := Update(list, task.Name, task); !errors.Is(err, errs.ErrInvalidArgument) {
			t.Errorf("Update(%s, days=0) = %v, want invalid argument", kind, err)
		}
	}
	task.TargetKind = TargetArchive
	task.Retention.Value = 1
	if err := Validate(task); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Errorf("Validate(archive, days=1) = %v, want invalid argument", err)
	}
}
