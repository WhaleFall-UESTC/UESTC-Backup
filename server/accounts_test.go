package main

import (
	"bytes"
	"errors"
	"io/fs"
	"sync"
	"testing"
)

func TestAccountRegistrationIsExclusive(t *testing.T) {
	store := testStore(t, t.TempDir())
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
	if _, err := store.authenticate(t.Context(), "同一账号", passwords[winner]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.authenticate(t.Context(), "同一账号", passwords[1-winner]); !errors.Is(err, errCredentials) {
		t.Fatalf("authenticate(losing registration) = %v, want invalid credentials", err)
	}
	var raw []byte
	if err := store.db.QueryRow("SELECT password_hash FROM accounts WHERE name_key=$1", accountKey("同一账号")).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(passwords[winner])) {
		t.Fatal("plaintext password in accounts")
	}
}
