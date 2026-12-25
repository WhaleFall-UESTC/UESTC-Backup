package repository

import (
	"errors"
	"slices"
	"testing"
	"time"

	"client/internal/errs"
)

func TestRetentionExpiry(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	cutoff := now.Add(-48 * time.Hour)
	versions := []VersionInfo{
		{ID: "newest", CreatedAt: now},
		{ID: "a", CreatedAt: cutoff.UTC()},
		{ID: "b", CreatedAt: cutoff},
		{ID: "oldest", CreatedAt: cutoff.Add(-time.Nanosecond)},
	}
	for _, tc := range []struct {
		name   string
		policy Retention
		list   []VersionInfo
		want   []VersionInfo
	}{
		{"legacy", Retention{}, versions, nil},
		{"all", Retention{"all", 0}, versions, nil},
		{"empty", Retention{"count", 1}, nil, nil},
		{"one", Retention{"count", 1}, versions, versions[1:]},
		{"tie", Retention{"count", 2}, versions, versions[2:]},
		{"exact count", Retention{"count", 4}, versions, nil},
		{"more", Retention{"count", 8}, versions, nil},
		{"exact age kept", Retention{"days", 2}, versions, versions[3:]},
		{"all old", Retention{"days", 1}, versions[1:], versions[2:]},
		{"last old", Retention{"days", 1}, versions[3:], nil},
		{"large days", Retention{"days", 2147483647}, versions, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.policy.Expired(tc.list, now)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("Expired() = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestRetentionRejectsInvalidInput(t *testing.T) {
	for _, policy := range []Retention{
		{"count", 0}, {"count", -1}, {"days", 0}, {"days", -1}, {"all", 1}, {"", 3}, {"week", 2},
	} {
		if got, err := policy.Expired(nil, time.Now()); !errors.Is(err, errs.ErrInvalidArgument) || len(got) != 0 {
			t.Errorf("Expired(%+v) = %v, %v, want invalid argument and no deletions", policy, got, err)
		}
	}
}
