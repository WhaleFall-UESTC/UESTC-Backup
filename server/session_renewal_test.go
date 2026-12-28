package main

import (
	"crypto/sha256"
	"testing"
)

func TestSessionRenewal(t *testing.T) {
	s := startRepo(t, t.TempDir())
	digest := sha256.Sum256([]byte(s.token))
	check := func(want int) {
		t.Helper()
		var days int
		err := s.store.db.QueryRow("SELECT ceil(extract(epoch FROM expires_at-now())/86400)::int FROM sessions WHERE token_hash=$1", digest[:]).Scan(&days)
		if err != nil || days != want {
			t.Fatalf("session remaining days = %d, %v, want %d", days, err, want)
		}
	}
	check(30)
	for _, days := range []int{8, 6} {
		if _, err := s.store.db.Exec("UPDATE sessions SET expires_at=now()+$2*interval '24 hours' WHERE token_hash=$1", digest[:], days); err != nil {
			t.Fatal(err)
		}
		s.request(t, "GET", "/versions", nil, 200)
		want := days
		if days == 6 {
			want = 30
		}
		check(want)
	}
}
