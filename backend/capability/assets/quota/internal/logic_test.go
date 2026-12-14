package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestEvaluate_TableDriven(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	overSince := now.Add(-24 * time.Hour)
	stale := now.Add(-8 * 24 * time.Hour)
	cases := []struct {
		name      string
		used      int64
		reserved  int64
		granted   int64
		dailyUsed int64
		dailyCap  int64
		overSince time.Time
		size      int64
		want      error
	}{
		{name: "inside_grant", used: 10, granted: 100, size: 10, dailyCap: 1000},
		{name: "daily_budget_hit", dailyUsed: 95, dailyCap: 100, granted: 1 << 40, size: 6, want: api.ErrDailyBudgetExceeded},
		{name: "daily_budget_exact_fit", dailyUsed: 94, dailyCap: 100, granted: 1 << 40, size: 6},
		{name: "first_breach_starts_grace", used: 95, granted: 100, size: 10},
		{name: "breach_inside_grace", used: 95, granted: 100, overSince: overSince, size: 10},
		{name: "breach_after_grace", used: 95, granted: 100, overSince: stale, size: 10, want: api.ErrOverLimit},
		{name: "reserved_counts_against_grant", used: 0, reserved: 95, granted: 100, overSince: stale, size: 10, want: api.ErrOverLimit},
		{name: "zero_size_is_invalid", granted: 100, size: 0, want: api.ErrInvalidInput},
		{name: "negative_size_is_invalid", granted: 100, size: -1, want: api.ErrInvalidInput},
		{name: "no_grant_means_unlimited", used: 1 << 40, granted: 0, size: 1 << 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Evaluate(tc.used, tc.reserved, tc.granted, tc.dailyUsed, tc.dailyCap, tc.overSince, now, tc.size)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
}

func TestGraceExpired_IsHalfOpenAtSevenDays(t *testing.T) {
	overSince := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if GraceExpired(overSince, overSince.Add(api.StorageOverLimitGracePeriod-time.Nanosecond)) {
		t.Fatal("grace reported expired one nanosecond early")
	}
	if !GraceExpired(overSince, overSince.Add(api.StorageOverLimitGracePeriod)) {
		t.Fatal("grace not expired at the boundary")
	}
	if GraceExpired(time.Time{}, overSince.Add(1000*time.Hour)) {
		t.Fatal("zero overSince reported expired")
	}
}

func TestDayAndUntilEndOfDay_AreUTCBased(t *testing.T) {
	at := time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC)
	if got := Day(at); got != "2026-12-14" {
		t.Fatalf("Day = %q", got)
	}
	if got := UntilEndOfDay(at); got != 30*time.Minute {
		t.Fatalf("UntilEndOfDay = %v", got)
	}
	if got := DayKey("u1", "2026-12-14"); got != "assets:quota:day:u1:2026-12-14" {
		t.Fatalf("DayKey = %q", got)
	}
}

func TestBuildStatus_ProjectsEveryField(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	stale := now.Add(-8 * 24 * time.Hour)
	got := BuildStatus("u1", 10, 20, 100, 30, 1000, stale, now)
	if got.UserID != "u1" || got.UsedBytes != 10 || got.ReservedBytes != 20 || got.GrantedBytes != 100 {
		t.Fatalf("status = %+v", got)
	}
	if !got.OverLimit || !got.GraceExpired {
		t.Fatalf("flags = %+v", got)
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil error wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
	if again := StoreError(wrapped); !errors.Is(again, api.ErrStoreUnavailable) {
		t.Fatalf("second wrap = %v", again)
	}
}
