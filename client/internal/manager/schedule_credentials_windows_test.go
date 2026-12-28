package manager

import (
	"crypto/rand"
	"testing"
)

func TestWindowsScheduleCredential(t *testing.T) {
	key := "UESTC-Backup/test/" + rand.Text()
	store := windowsScheduleCredentials{}
	t.Cleanup(func() {
		if err := store.remove(key); err != nil {
			t.Error(err)
		}
	})

	const password = "临时测试·🗝️"
	if err := store.write(key, password); err != nil {
		t.Fatal(err)
	}
	if got, err := (windowsScheduleCredentials{}).read(key); err != nil || got != password {
		t.Fatalf("credential read: matches = %v, error = %v", got == password, err)
	}
	if err := store.remove(key); err != nil {
		t.Fatal(err)
	}
	if got, err := store.read(key); err != nil || got != "" {
		t.Fatalf("deleted credential: empty = %v, error = %v", got == "", err)
	}
}
