package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestBackoff_TableDriven(t *testing.T) {
	unit := 15 * time.Second
	cases := []struct {
		attempts int
		want     time.Duration
	}{
		{attempts: 0, want: 15 * time.Second},
		{attempts: 1, want: 15 * time.Second},
		{attempts: 2, want: 30 * time.Second},
		{attempts: 3, want: 60 * time.Second},
		{attempts: 8, want: 32 * time.Minute},
		{attempts: 9, want: 64 * time.Minute},
		{attempts: 100, want: 64 * time.Minute},
	}
	for _, tc := range cases {
		if got := Backoff(tc.attempts, unit, 8); got != tc.want {
			t.Fatalf("Backoff(%d) = %v, want %v", tc.attempts, got, tc.want)
		}
	}
	if got := Backoff(1, 0, 8); got != 15*time.Second {
		t.Fatalf("default unit = %v", got)
	}
}

func TestClaimLimit_ClampsToBatch(t *testing.T) {
	cases := []struct {
		limit, batch, want int
	}{
		{limit: 0, batch: 32, want: 32},
		{limit: 5, batch: 32, want: 5},
		{limit: 100, batch: 32, want: 32},
		{limit: -1, batch: 32, want: 32},
		{limit: 100, batch: 0, want: 32},
	}
	for _, tc := range cases {
		if got := ClaimLimit(tc.limit, tc.batch); got != tc.want {
			t.Fatalf("ClaimLimit(%d,%d) = %d, want %d", tc.limit, tc.batch, got, tc.want)
		}
	}
}

func TestNextAttempt_IsUTCAndAddsTheBackoff(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))
	got := NextAttempt(now, 2, 15*time.Second, 8)
	if got.Location() != time.UTC {
		t.Fatalf("location = %v", got.Location())
	}
	if !got.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("next = %v", got)
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
	if again := StoreError(wrapped); !errors.Is(again, api.ErrStoreUnavailable) {
		t.Fatalf("second wrap = %v", again)
	}
}
