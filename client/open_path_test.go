package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRevealCommand(t *testing.T) {
	tests := []struct {
		name      string
		goos      string
		path      string
		directory bool
		want      []string
	}{
		{name: "windows directory", goos: "windows", path: `C:\Docs`, directory: true, want: []string{"explorer", `C:\Docs`}},
		{name: "windows file", goos: "windows", path: `C:\Backup\a.dbkp`, want: []string{"explorer", "/select,", `C:\Backup\a.dbkp`}},
		{name: "mac directory", goos: "darwin", path: "/Docs", directory: true, want: []string{"open", "/Docs"}},
		{name: "mac file", goos: "darwin", path: "/Backup/a.dbkp", want: []string{"open", "-R", "/Backup/a.dbkp"}},
		{name: "linux directory", goos: "linux", path: "/Docs", directory: true, want: []string{"xdg-open", "/Docs"}},
		{name: "linux file", goos: "linux", path: "/Backup/a.dbkp", want: []string{"xdg-open", filepath.Dir("/Backup/a.dbkp")}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := revealCommand(tt.goos, tt.path, tt.directory)
			if !reflect.DeepEqual(cmd.Args, tt.want) {
				t.Errorf("revealCommand() args = %q, want %q", cmd.Args, tt.want)
			}
		})
	}
}
