package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
)

func TestGraceExpired(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	grace := time.Duration(api.DefaultGracePeriodDays) * 24 * time.Hour
	if GraceExpired(time.Time{}, now, grace) {
		t.Fatal("zero clock is not expired")
	}
	just := now.Add(-time.Hour)
	if GraceExpired(just, now, grace) {
		t.Fatal("one hour over limit is inside grace")
	}
	long := now.Add(-grace).Add(-time.Minute)
	if !GraceExpired(long, now, grace) {
		t.Fatal("past grace window is expired")
	}
}

func TestEvaluateBudgetFirstThenGrant(t *testing.T) {
	now := time.Now()
	grace := time.Duration(api.DefaultGracePeriodDays) * 24 * time.Hour
	const budget int64 = 1000
	// Budget exhausted first.
	if err := Evaluate(0, 0, 1000, 50, 100, time.Time{}, now, grace, 60); !errors.Is(err, api.ErrDailyBudgetExceeded) {
		t.Fatalf("budget = %v, want ErrDailyBudgetExceeded", err)
	}
	// Under grant: admitted.
	if err := Evaluate(0, 0, 1000, 0, budget, time.Time{}, now, grace, 60); err != nil {
		t.Fatalf("under grant = %v", err)
	}
	// First breach with no clock: admitted to open the grace window.
	if err := Evaluate(900, 0, 1000, 0, budget, time.Time{}, now, grace, 200); err != nil {
		t.Fatalf("first breach = %v, want admitted", err)
	}
	// Inside grace: admitted.
	if err := Evaluate(900, 0, 1000, 0, budget, now.Add(-time.Hour), now, grace, 200); err != nil {
		t.Fatalf("inside grace = %v, want admitted", err)
	}
	// Expired grace: refused.
	expired := now.Add(-grace).Add(-time.Minute)
	if err := Evaluate(900, 0, 1000, 0, budget, expired, now, grace, 200); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("expired grace = %v, want ErrOverLimit", err)
	}
	// Non-positive size.
	if err := Evaluate(0, 0, 1000, 0, budget, time.Time{}, now, grace, 0); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("zero size = %v, want ErrInvalidInput", err)
	}
}

func TestBuildStatusReadOnlyAfterExpiry(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	grace := time.Duration(api.DefaultGracePeriodDays) * 24 * time.Hour
	st := BuildStatus("u1", 10, 15, 2, 5, 5, 0, 100, now.Add(-grace).Add(-time.Minute), grace, now)
	if !st.OverLimit || !st.GraceExpired || !st.ReadOnly {
		t.Fatalf("status = %+v, want over/expired/read-only", st)
	}
	if st.EffectiveBytes != 15 {
		t.Fatalf("effective = %d, want 15", st.EffectiveBytes)
	}
	st = BuildStatus("u1", 10, 15, 3, 2, 5, 0, 100, time.Time{}, grace, now)
	if st.OverLimit || st.ReadOnly {
		t.Fatalf("healthy status = %+v, want admitted", st)
	}
}
