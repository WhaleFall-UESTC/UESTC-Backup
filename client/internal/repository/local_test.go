package repository

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLocalLifecycle(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenLocal(dir); err == nil {
		t.Fatal("OpenLocal accepted an uninitialized directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("ReadDir() = %v, %v, want empty", entries, err)
	}
	if _, err := InitLocal(dir); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, localMarker)
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(marker, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := InitLocal(dir); err != nil {
		t.Fatal(err)
	}
	local, err := OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(marker)
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("marker changed: %v, %v", info, err)
	}
	ctx := context.Background()
	if got, err := local.ListVersions(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ListVersions() = %v, %v, want empty list", got, err)
	}

}

func TestListVersionsReadsCommittedRecords(t *testing.T) {
	dir := t.TempDir()
	local, err := InitLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	stamp := time.Unix(1, 0).UTC()
	versions := filepath.Join(dir, "versions")
	if err := os.Mkdir(versions, 0700); err != nil {
		t.Fatal(err)
	}
	version := Version{Info: VersionInfo{ID: "00000000000000000000000000000001", CreatedAt: stamp.UTC()}, Manifest: []byte{1, 2}}
	data, err := json.Marshal(version)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(versions, string(version.Info.ID)+".json")
	for path, contents := range map[string][]byte{file: data, filepath.Join(versions, "pending.tmp"): []byte("partial")} {
		if err := os.WriteFile(path, contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := local.ListVersions(ctx); err != nil || !reflect.DeepEqual(got, []VersionInfo{version.Info}) {
		t.Fatalf("ListVersions() = %v, %v, want %v", got, err, version.Info)
	}
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := local.ListVersions(ctx); err == nil {
		t.Fatal("ListVersions accepted an invalid version")
	}
}

func TestInitLocalPreservesNonEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	want := "所选文件夹已有内容，无法在这里新建备份。请新建或选择一个空文件夹。如果要继续使用已有备份，请选择原来的备份文件夹。"
	if _, err := InitLocal(dir); err == nil || err.Error() != want {
		t.Fatalf("InitLocal(%q) = %v, want %q", dir, err, want)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "keep" {
		t.Fatalf("ReadFile() = %q, %v, want keep", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, localMarker)); !os.IsNotExist(err) {
		t.Fatalf("Stat(marker) = %v, want not exist", err)
	}
}
