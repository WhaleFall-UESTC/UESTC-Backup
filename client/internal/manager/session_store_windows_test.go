package manager

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsSessionStore(t *testing.T) {
	store := systemSessionStore()
	origin := "https://" + rand.Text() + ".invalid"
	token := rand.Text()
	if err := store.save(origin, token); err != nil {
		if err == windows.ERROR_NO_SUCH_LOGON_SESSION {
			t.Skip("Windows credential manager requires a user logon session")
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.remove(origin); err != nil {
			t.Error(err)
		}
	})
	got, err := systemSessionStore().load(origin)
	if err != nil || got != token {
		t.Fatalf("load saved credential = match %t, error %v", got == token, err)
	}
	if err := store.remove(origin); err != nil {
		t.Fatal(err)
	}
	if got, err := store.load(origin); err != nil || got != "" {
		t.Fatalf("load deleted credential = present %t, error %v", got != "", err)
	}
}
