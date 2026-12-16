package query

import (
	"testing"
	"time"
)

func TestRebind_ConvertsEveryPlaceholderForPostgres(t *testing.T) {
	if got := Rebind("SELECT ? , ? FROM t WHERE a = ?", "postgres"); got != "SELECT $1 , $2 FROM t WHERE a = $3" {
		t.Fatalf("postgres rebind = %q", got)
	}
	if got := Rebind("SELECT ? FROM t WHERE a = ?", "sqlite"); got != "SELECT ? FROM t WHERE a = ?" {
		t.Fatalf("sqlite rebind = %q", got)
	}
}

func TestTime_RoundTripsAndOrdersLexicographically(t *testing.T) {
	early := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	late := early.Add(90 * time.Minute)
	if Time(time.Time{}) != "" {
		t.Fatal("zero time is not empty")
	}
	if !(Time(early) < Time(late)) {
		t.Fatalf("layout does not order: %q vs %q", Time(early), Time(late))
	}
	parsed, err := ParseTime(Time(early))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !parsed.Equal(early) {
		t.Fatalf("round trip = %s", parsed)
	}
	if zero, err := ParseTime(""); err != nil || !zero.IsZero() {
		t.Fatalf("empty timestamp = %s, %v", zero, err)
	}
	if _, err := ParseTime("not-a-time"); err == nil {
		t.Fatal("garbage timestamp accepted")
	}
}

func TestNullableTime_NilForZero(t *testing.T) {
	if NullableTime(time.Time{}) != nil {
		t.Fatal("zero time is not NULL")
	}
	if got := NullableTime(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)); got != "2026-12-14T00:00:00.000Z" {
		t.Fatalf("nullable time = %v", got)
	}
}

func TestBool_AcceptsEveryDriverShape(t *testing.T) {
	cases := []struct {
		in   any
		want bool
		ok   bool
	}{
		{true, true, true},
		{false, false, true},
		{int64(1), true, true},
		{int64(0), false, true},
		{[]byte("t"), true, true},
		{"FALSE", false, true},
		{[]byte("1"), true, true},
		{3.5, false, false},
		{"maybe", false, false},
	}
	for _, tc := range cases {
		got, err := Bool(tc.in)
		if (err == nil) != tc.ok {
			t.Fatalf("Bool(%v) err = %v, want ok=%v", tc.in, err, tc.ok)
		}
		if tc.ok && got != tc.want {
			t.Fatalf("Bool(%v) = %v", tc.in, got)
		}
	}
	if BoolInt(true) != 1 || BoolInt(false) != 0 {
		t.Fatal("BoolInt is not 1/0")
	}
}

// PostgreSQL boolean columns reject an integer bind with "cannot find encode
// plan for bool"; SQLite wants 0/1. BoolParam must therefore be dialect-aware.
func TestBoolParam_UsesNativeBoolForPostgres(t *testing.T) {
	if got := BoolParam(true, "postgres"); got != true {
		t.Fatalf("postgres true = %#v, want native bool true", got)
	}
	if got := BoolParam(false, "postgres"); got != false {
		t.Fatalf("postgres false = %#v, want native bool false", got)
	}
	if got := BoolParam(true, "sqlite"); got != 1 {
		t.Fatalf("sqlite true = %#v, want int 1", got)
	}
	if got := BoolParam(false, "sqlite"); got != 0 {
		t.Fatalf("sqlite false = %#v, want int 0", got)
	}
}
