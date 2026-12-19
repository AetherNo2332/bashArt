package query

import (
	"testing"
	"time"
)

func TestTime_RoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	stamp := Time(now)
	parsed, err := ParseTime(stamp)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !parsed.Equal(now) {
		t.Fatalf("round trip = %s, want %s", parsed, now)
	}
}

func TestNullableTime_NonZero(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	got, ok := NullableTime(now).(string)
	if !ok || got != Time(now) {
		t.Fatalf("non-zero nullable = %v", got)
	}
}

func TestNullableTime_ZeroIsNil(t *testing.T) {
	if NullableTime(time.Time{}) != nil {
		t.Fatal("zero time must render as NULL")
	}
}

func TestParseTime_EmptyIsZero(t *testing.T) {
	parsed, err := ParseTime("")
	if err != nil {
		t.Fatalf("parse empty: %v", err)
	}
	if !parsed.IsZero() {
		t.Fatalf("empty parse = %s", parsed)
	}
}
