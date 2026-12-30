package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

func seedActivity(b *memoryBackend, userID, day string, logins int, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.activity[userID+"|"+day] = activityRow{userID: userID, day: day, logins: logins, first: now, last: now}
}

// TestActivity_RegisterAndLoginRecordLoginActivity proves every successful
// admission path writes one ledger fact per (user, day), and a repeat login
// the same day accumulates the count instead of inserting a second row.
func TestActivity_RegisterAndLoginRecordLoginActivity(t *testing.T) {
	ctx := context.Background()
	module, b := newModuleForTest(t)

	if _, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
		t.Fatalf("register alice: %v", err)
	}
	if _, err := module.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob"); err != nil {
		t.Fatalf("register bob: %v", err)
	}
	if _, err := module.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{}); err != nil {
		t.Fatalf("login bob: %v", err)
	}

	day := b.now.UTC().Format("2006-01-02")
	b.mu.Lock()
	userIDs := map[string]string{}
	for _, u := range b.users {
		userIDs[u.Username] = u.ID
	}
	alice := b.activity[userIDs["alice"]+"|"+day]
	bob := b.activity[userIDs["bob"]+"|"+day]
	b.mu.Unlock()
	if alice.logins != 1 {
		t.Fatalf("alice logins = %d, want 1 (register only)", alice.logins)
	}
	if bob.logins != 2 {
		t.Fatalf("bob logins = %d, want 2 (register + one login)", bob.logins)
	}
}

// TestActivity_FailedLoginWritesNothing proves a rejected credential never
// creates or bumps a ledger row.
func TestActivity_FailedLoginWritesNothing(t *testing.T) {
	ctx := context.Background()
	module, b := newModuleForTest(t)
	if _, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := module.Login(ctx, "alice", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("wrong password = %v, want unauthenticated", err)
	}
	day := b.now.UTC().Format("2006-01-02")
	b.mu.Lock()
	var aliceID string
	for _, u := range b.users {
		if u.Username == "alice" {
			aliceID = u.ID
		}
	}
	row := b.activity[aliceID+"|"+day]
	b.mu.Unlock()
	if row.logins != 1 {
		t.Fatalf("failed login bumped logins to %d, want 1", row.logins)
	}
}

// TestActivity_MetricsWindowsTrendAndZeros pins the window bounds, previous
// period, delta / basis-point rule and the zero-filled trend against the fixed
// injected clock.
func TestActivity_MetricsWindowsTrendAndZeros(t *testing.T) {
	ctx := context.Background()
	module, b := newModuleForTest(t)
	now := b.now.UTC()
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")

	seedActivity(b, "u1", today, 1, now)
	seedActivity(b, "u2", today, 1, now)
	seedActivity(b, "u1", yesterday, 1, now)

	res, err := module.UserActivityMetrics(ctx, api.UserActivityQuery{})
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	if res.AsOf != today {
		t.Fatalf("as_of = %q, want %q", res.AsOf, today)
	}
	if res.Scope != api.ActivityScopeLoginActive {
		t.Fatalf("scope = %q", res.Scope)
	}
	if res.WindowDays != api.ActivityTrendDaysDefault {
		t.Fatalf("window_days = %d, want %d", res.WindowDays, api.ActivityTrendDaysDefault)
	}
	if res.DAU.Current != 2 || res.DAU.Previous != 1 || res.DAU.Delta != 1 {
		t.Fatalf("DAU = %+v", res.DAU)
	}
	if res.WAU.Current != 2 || res.WAU.Previous != 0 {
		t.Fatalf("WAU = %+v", res.WAU)
	}
	if res.MAU.Current != 2 || res.MAU.Previous != 0 {
		t.Fatalf("MAU = %+v", res.MAU)
	}
	if res.DAU.RateBPS == nil {
		t.Fatal("DAU rate_bps should be set when previous period > 0")
	}
	if *res.DAU.RateBPS != 10000 {
		t.Fatalf("DAU rate_bps = %d, want 10000 (1 -> 2)", *res.DAU.RateBPS)
	}
	if res.WAU.RateBPS != nil || res.MAU.RateBPS != nil {
		t.Fatal("rate_bps must be nil when previous period is 0")
	}

	if len(res.Trend) != api.ActivityTrendDaysDefault {
		t.Fatalf("trend length = %d, want %d", len(res.Trend), api.ActivityTrendDaysDefault)
	}
	last := res.Trend[len(res.Trend)-1]
	if last.Day != today || last.ActiveUsers != 2 || last.Logins != 2 {
		t.Fatalf("today trend day = %+v", last)
	}
	prev := res.Trend[len(res.Trend)-2]
	if prev.Day != yesterday || prev.ActiveUsers != 1 || prev.Logins != 1 {
		t.Fatalf("yesterday trend day = %+v", prev)
	}
	zero := res.Trend[len(res.Trend)-3]
	if zero.ActiveUsers != 0 || zero.Logins != 0 {
		t.Fatalf("empty trend day = %+v, want explicit zeros", zero)
	}
}

// TestActivity_MetricsEmptyLedgerServesZeros proves an empty ledger returns
// explicit zeros and a zero-filled trend, never an error.
func TestActivity_MetricsEmptyLedgerServesZeros(t *testing.T) {
	ctx := context.Background()
	module, _ := newModuleForTest(t)
	res, err := module.UserActivityMetrics(ctx, api.UserActivityQuery{TrendDays: 7})
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	if res.DAU.Current != 0 || res.DAU.Previous != 0 || res.WAU.Current != 0 || res.MAU.Current != 0 {
		t.Fatalf("empty ledger metrics = %+v", res)
	}
	if len(res.Trend) != 7 {
		t.Fatalf("trend length = %d, want 7", len(res.Trend))
	}
	for _, day := range res.Trend {
		if day.ActiveUsers != 0 || day.Logins != 0 {
			t.Fatalf("empty trend day = %+v", day)
		}
	}
}

// TestActivity_MetricsErrorPropagation proves a ledger failure surfaces as
// unavailable rather than being swallowed into zeros.
func TestActivity_MetricsErrorPropagation(t *testing.T) {
	ctx := context.Background()
	module, b := newModuleForTest(t)
	b.activityErr = api.ErrUnavailable
	if _, err := module.UserActivityMetrics(ctx, api.UserActivityQuery{}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("metrics error = %v, want unavailable", err)
	}
}

// TestActivity_InvalidTrendDaysRejected proves an out-of-range trend window is
// ErrInvalid; zero resolves to the default.
func TestActivity_InvalidTrendDaysRejected(t *testing.T) {
	ctx := context.Background()
	module, _ := newModuleForTest(t)
	if _, err := module.UserActivityMetrics(ctx, api.UserActivityQuery{TrendDays: 91}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("days=91 = %v, want invalid", err)
	}
	if _, err := module.UserActivityMetrics(ctx, api.UserActivityQuery{TrendDays: 0}); err != nil {
		t.Fatalf("days=0 default = %v", err)
	}
}
