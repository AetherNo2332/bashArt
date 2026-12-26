package store

import (
	"context"
	"testing"
)

// TestSQLite_TotalAvailableMicrocredits_SumsAvailableOnly pins the cross-user
// aggregate balance on a real database: the total sums available_microcredits
// across every account, reserved credits are excluded, and an empty account
// table yields zero. This locks the aggregate shape (available-only, all
// accounts), not a specific total number.
func TestSQLite_TotalAvailableMicrocredits_SumsAvailableOnly(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	// An empty account table yields zero.
	empty, err := s.TotalAvailableMicrocredits(ctx)
	if err != nil {
		t.Fatalf("empty total: %v", err)
	}
	if empty.Int64() != 0 {
		t.Fatalf("empty total = %d, want 0", empty.Int64())
	}

	seed(t, db, `INSERT INTO credit_accounts (user_id, available_microcredits, reserved_microcredits, version)
		VALUES (?, ?, ?, ?)`, "u1", 500, 120, 1)
	seed(t, db, `INSERT INTO credit_accounts (user_id, available_microcredits, reserved_microcredits, version)
		VALUES (?, ?, ?, ?)`, "u2", 300, 0, 1)

	total, err := s.TotalAvailableMicrocredits(ctx)
	if err != nil {
		t.Fatalf("overview total: %v", err)
	}
	// u1 available 500 + u2 available 300 = 800; the 120 reserved on u1 is excluded.
	if total.Int64() != 800 {
		t.Fatalf("overview total = %d, want 800", total.Int64())
	}
}
