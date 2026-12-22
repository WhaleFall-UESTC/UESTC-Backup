package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"client/internal/errs"
)

func TestTargetKinds(t *testing.T) {
	src, repo := t.TempDir(), t.TempDir()
	path := filepath.Join(t.TempDir(), "tasks.json")
	if err := os.WriteFile(path, []byte(`[{"id":"old","name":"old"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := Load(path)
	if err != nil || len(list) != 1 || list[0].TargetKind != TargetArchive {
		t.Fatalf("Load(legacy) = %v, %v, want archive", list, err)
	}
	for _, task := range []Task{
		{Name: "archive", Source: src, Destination: filepath.Join(repo, "a.dbkp")},
		{Name: "local", Source: src, Destination: repo, TargetKind: TargetLocal},
		{Name: "remote", Source: src, Destination: " /Example:repository/../测试 ", TargetKind: TargetRemote},
	} {
		list, err = Add(list, task)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := Save(path, list); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got) != 4 || got[1].TargetKind != TargetArchive || got[2].TargetKind != TargetLocal ||
		got[3].TargetKind != TargetRemote || got[3].Destination != " /Example:repository/../测试 " {
		t.Fatalf("Load() = %v, %v, want all targets", got, err)
	}
}

func TestRejectInvalidTargets(t *testing.T) {
	src, repo := t.TempDir(), t.TempDir()
	path := filepath.Join(t.TempDir(), "tasks.json")
	for _, task := range []Task{
		{Name: "empty", Source: src},
		{Name: "inside", Source: src, Destination: src, TargetKind: TargetLocal},
		{Name: "unknown", Source: src, Destination: repo, TargetKind: "unknown"},
	} {
		if _, err := Add(nil, task); err == nil {
			t.Errorf("Add(%v) accepted invalid target", task)
		}
	}
	if err := os.WriteFile(path, []byte(`[{"id":"bad","target_kind":"unknown"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load accepted an unknown target")
	}
}

func TestLocalTargetRejectsDirectoryLinkIntoSource(t *testing.T) {
	source := t.TempDir()
	subdir := filepath.Join(source, "nested")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(subdir, link); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	task := Task{Name: "local", Source: source, Destination: link, TargetKind: TargetLocal}
	if err := Validate(task); !errors.Is(err, errs.ErrInvalidArgument) {
		t.Fatalf("Validate(%v) = %v, want invalid argument", task, err)
	}
}
