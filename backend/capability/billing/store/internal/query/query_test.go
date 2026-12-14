package query

import (
	"math/big"
	"strings"
	"testing"
	"time"
)

// TestRebind pins the portable placeholder conversion.
func TestRebind(t *testing.T) {
	cases := []struct {
		statement string
		dialect   string
		want      string
	}{
		{"SELECT 1 WHERE a = ? AND b = ?", "postgres", "SELECT 1 WHERE a = $1 AND b = $2"},
		{"SELECT 1 WHERE a = ?", "sqlite", "SELECT 1 WHERE a = ?"},
		{"SELECT 1", "postgres", "SELECT 1"},
		{"", "postgres", ""},
	}
	for _, tc := range cases {
		if got := Rebind(tc.statement, tc.dialect); got != tc.want {
			t.Errorf("Rebind(%q, %q) = %q, want %q", tc.statement, tc.dialect, got, tc.want)
		}
	}
}

// TestLockRow_IsDialectAware is the row-lock table: the two critical reads of
// the store ("account and payment order, read then conditionally updated") get
// SELECT ... FOR UPDATE on Postgres, with $n placeholders, and nothing but the
// bare statement on SQLite. A row lock leaking into SQLite is a syntax error on
// a real database, which is why it is pinned here as well as asserted by the
// real-SQLite suite.
func TestLockRow_IsDialectAware(t *testing.T) {
	cases := []struct {
		name      string
		statement string
		dialect   string
		want      string
		wantLock  bool
	}{
		{
			name:      "account row lock on postgres",
			statement: "SELECT user_id, available_microcredits, reserved_microcredits, version FROM credit_accounts WHERE user_id = ?",
			dialect:   Postgres,
			want:      "SELECT user_id, available_microcredits, reserved_microcredits, version FROM credit_accounts WHERE user_id = $1 FOR UPDATE",
			wantLock:  true,
		},
		{
			name:      "payment order row lock on postgres",
			statement: "SELECT id, user_id, status FROM payment_orders WHERE id = ?",
			dialect:   Postgres,
			want:      "SELECT id, user_id, status FROM payment_orders WHERE id = $1 FOR UPDATE",
			wantLock:  true,
		},
		{
			name:      "placeholder order survives the lock on postgres",
			statement: "SELECT 1 FROM t WHERE a = ? AND b = ?",
			dialect:   Postgres,
			want:      "SELECT 1 FROM t WHERE a = $1 AND b = $2 FOR UPDATE",
			wantLock:  true,
		},
		{
			name:      "account row lock on sqlite",
			statement: "SELECT user_id, available_microcredits, reserved_microcredits, version FROM credit_accounts WHERE user_id = ?",
			dialect:   SQLite,
			want:      "SELECT user_id, available_microcredits, reserved_microcredits, version FROM credit_accounts WHERE user_id = ?",
			wantLock:  false,
		},
		{
			name:      "payment order row lock on sqlite",
			statement: "SELECT id, user_id, status FROM payment_orders WHERE id = ?",
			dialect:   SQLite,
			want:      "SELECT id, user_id, status FROM payment_orders WHERE id = ?",
			wantLock:  false,
		},
		{
			name:      "no placeholder on sqlite",
			statement: "SELECT 1",
			dialect:   SQLite,
			want:      "SELECT 1",
			wantLock:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := LockRow(tc.statement, tc.dialect)
			if got != tc.want {
				t.Fatalf("LockRow(%q, %q) = %q, want %q", tc.statement, tc.dialect, got, tc.want)
			}
			if locked := strings.Contains(got, LockClause); locked != tc.wantLock {
				t.Fatalf("lock clause present = %v, want %v (%q)", locked, tc.wantLock, got)
			}
			switch tc.dialect {
			case SQLite:
				if strings.Contains(got, "FOR UPDATE") || strings.Contains(got, "$") {
					t.Fatalf("sqlite statement carries a postgres artifact: %q", got)
				}
			case Postgres:
				if strings.Contains(got, "?") {
					t.Fatalf("postgres statement kept a portable placeholder: %q", got)
				}
			}
		})
	}
}

// TestMoney_RejectsAnAmountThatDoesNotFitBIGINT is the silent-truncation guard.
func TestMoney_RejectsAnAmountThatDoesNotFitBIGINT(t *testing.T) {
	if _, err := Money(*big.NewInt(0)); err != nil {
		t.Fatalf("zero rejected: %v", err)
	}
	tooBig := new(big.Int).Lsh(big.NewInt(1), 70)
	if _, err := Money(*tooBig); err == nil {
		t.Fatal("an amount above int64 was silently truncated")
	}
	if _, err := Money(*big.NewInt(-42)); err != nil {
		t.Fatalf("negative rejected: %v", err)
	}
}

// TestTime_RoundTrips keeps the TEXT timestamp codec exact.
func TestTime_RoundTrips(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 30, 45, 123456789, time.UTC)
	encoded := Time(at)
	decoded, err := ParseTime(encoded)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !decoded.Equal(at) {
		t.Fatalf("round trip = %v, want %v", decoded, at)
	}
	if Time(time.Time{}) != "" {
		t.Fatal("zero time is not empty")
	}
	zero, err := ParseTime("")
	if err != nil || !zero.IsZero() {
		t.Fatalf("empty time = %v, %v", zero, err)
	}
	if _, err := ParseTime("not-a-time"); err == nil {
		t.Fatal("garbage timestamp accepted")
	}
}

// TestBool_IsDialectAware keeps SQLite and Postgres happy.
func TestBool_IsDialectAware(t *testing.T) {
	if got := Bool(true, "postgres"); got != "TRUE" {
		t.Fatalf("postgres true = %v", got)
	}
	if got := Bool(false, "postgres"); got != "FALSE" {
		t.Fatalf("postgres false = %v", got)
	}
	if got := Bool(true, "sqlite"); got != int64(1) {
		t.Fatalf("sqlite true = %v", got)
	}
	if got := Bool(false, "sqlite"); got != int64(0) {
		t.Fatalf("sqlite false = %v", got)
	}
}

// TestIn_EmptyListMatchesNothing keeps a filtered query from widening.
func TestIn_EmptyListMatchesNothing(t *testing.T) {
	clause, args := In("entry_type", 0)
	if clause != "1 = 0" || args != nil {
		t.Fatalf("empty IN = %q %v", clause, args)
	}
	clause, _ = In("entry_type", 2)
	if clause != "entry_type IN (?, ?)" {
		t.Fatalf("clause = %q", clause)
	}
	if !strings.Contains(Placeholders(3), "?, ?, ?") {
		t.Fatalf("placeholders = %q", Placeholders(3))
	}
	values := AnyArgs([]string{"a", "b"})
	if len(values) != 2 || values[1] != "b" {
		t.Fatalf("args = %v", values)
	}
}

// TestFromInt64_DecodesTheStoredAmount keeps the money conversion one-way safe.
func TestFromInt64_DecodesTheStoredAmount(t *testing.T) {
	decoded := FromInt64(1_234_567)
	if decoded.Int64() != 1_234_567 {
		t.Fatalf("decoded = %d", decoded.Int64())
	}
}
