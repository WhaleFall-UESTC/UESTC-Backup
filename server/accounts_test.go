package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAccountRegistrationIsExclusive(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	passwords := []string{"first-password", "second-password"}
	results := make([]error, len(passwords))
	var wg sync.WaitGroup
	for i, password := range passwords {
		wg.Go(func() { results[i] = store.register(t.Context(), "同一账号", password) })
	}
	wg.Wait()
	winner := 0
	if results[1] == nil {
		winner = 1
	}
	if results[winner] != nil || !errors.Is(results[1-winner], fs.ErrExist) {
		t.Fatalf("register() = %v, want one success and one conflict", results)
	}
	if _, err := store.authenticate("同一账号", passwords[winner]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.authenticate("同一账号", passwords[1-winner]); !errors.Is(err, errCredentials) {
		t.Fatalf("authenticate(losing registration) = %v, want invalid credentials", err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "accounts"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("ReadDir(accounts) = %v, %v, want one account", entries, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "accounts", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(passwords[winner])) {
		t.Fatal("account file contains a plaintext password")
	}
}
