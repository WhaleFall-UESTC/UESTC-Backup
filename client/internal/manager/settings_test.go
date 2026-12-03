package manager

import (
	"errors"
	"os"
	"testing"

	"client/internal/errs"
)

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	useTempConfig(t)

	got, err := GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() error = %v", err)
	}
	if got != defaultSettings() {
		t.Errorf("GetSettings() = %+v, want %+v", got, defaultSettings())
	}

	want := Settings{DefaultAlgorithm: "huffman", RestoreConflict: 3}
	if err := SaveSettings(want); err != nil {
		t.Fatalf("SaveSettings() error = %v", err)
	}
	got, err = GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() after save: error = %v", err)
	}
	if got != want {
		t.Errorf("GetSettings() after save = %+v, want %+v", got, want)
	}
}

func TestSettingsRejectInvalidValues(t *testing.T) {
	useTempConfig(t)

	tests := []Settings{
		{DefaultAlgorithm: "zip", RestoreConflict: 2},
		{DefaultAlgorithm: "", RestoreConflict: 2},
		{DefaultAlgorithm: "lz77", RestoreConflict: -1},
		{DefaultAlgorithm: "lz77", RestoreConflict: 4},
	}
	for _, tc := range tests {
		if err := SaveSettings(tc); !errors.Is(err, errs.ErrInvalidArgument) {
			t.Errorf("SaveSettings(%+v) error = %v, want errs.ErrInvalidArgument", tc, err)
		}
	}
}

func TestSettingsRejectInvalidFile(t *testing.T) {
	useTempConfig(t)
	path, err := SettingsPath()
	if err != nil {
		t.Fatalf("SettingsPath() error = %v", err)
	}

	tests := []string{
		"not json",
		`{"default_algorithm":"lz77","restore_conflict":2,"extra":true}`,
		`{"default_algorithm":"zip","restore_conflict":2}`,
		`{"default_algorithm":"lz77","restore_conflict":2} {}`,
	}
	for _, data := range tests {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := GetSettings(); !errors.Is(err, errs.ErrInvalidArgument) {
			t.Errorf("GetSettings() on %q: error = %v, want errs.ErrInvalidArgument", data, err)
		}
	}
}
