package clock

import (
	"testing"
	"time"
)

func TestNew_RejectsMissingNow(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("expected error for nil Now")
	}
}

func TestFixed_IsDeterministic(t *testing.T) {
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	c, err := New(Deps{Now: Fixed(at).Now})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if !c.Now().Equal(at) {
		t.Fatalf("Now = %v, want %v", c.Now(), at)
	}
	if got := c.Since(at.Add(-time.Minute)); got != time.Minute {
		t.Fatalf("Since = %v", got)
	}
	if !Fixed(at).Now().Equal(at) {
		t.Fatal("Fixed clock drifted")
	}
}

func TestZeroClock_DoesNotPanic(t *testing.T) {
	var c Clock
	if !c.Now().IsZero() {
		t.Fatal("zero clock must report zero time, not a hidden global")
	}
}

func TestLoadLocation(t *testing.T) {
	loc, err := LoadLocation("", "Asia/Shanghai")
	if err != nil {
		t.Fatalf("fallback load: %v", err)
	}
	if loc.String() != "Asia/Shanghai" {
		t.Fatalf("loc = %s", loc)
	}
	if _, err := LoadLocation("Not/AZone", "Asia/Shanghai"); err == nil {
		t.Fatal("unknown zone must not silently fall back")
	}
	if _, err := LoadLocation("", ""); err == nil {
		t.Fatal("empty zone must error")
	}
	utz, err := Zone("", "UTC")
	if err != nil || utz != time.UTC {
		t.Fatalf("Zone fallback = %v, %v", utz, err)
	}
	if bad, err := Zone("Nope/Nope", ""); err == nil || bad != time.UTC {
		t.Fatal("Zone must return UTC plus an error for an unknown zone")
	}
}
