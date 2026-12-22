package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"client/internal/tasks"
)

func TestRepositoryBindingReopensSavedTask(t *testing.T) {
	config := t.TempDir()
	t.Setenv("APPDATA", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	app := &App{ctx: context.Background()}
	dir := t.TempDir()
	if got := app.OpenLocalRepository(dir); got.Code == 0 {
		t.Fatal("OpenLocalRepository accepted an uninitialized directory")
	}
	task := tasks.Task{Name: "local", Source: t.TempDir(), Destination: dir, TargetKind: tasks.TargetLocal, Algorithm: "lz77"}
	if got := app.AddTask(task); got.Code != 0 {
		t.Fatalf("AddTask() = %+v, want success", got)
	}

	reopened := (&App{ctx: context.Background()}).OpenLocalRepository(dir)
	if reopened.Code != 0 || reopened.Path != dir || reopened.Versions == nil || len(reopened.Versions) != 0 {
		t.Fatalf("OpenLocalRepository() = %+v, want empty repository", reopened)
	}
	data, err := json.Marshal(reopened)
	if err != nil || !strings.Contains(string(data), `"versions":[]`) {
		t.Fatalf("Marshal() = %s, %v, want versions:[]", data, err)
	}
}
