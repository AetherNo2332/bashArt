package store

// Real-database coverage of the overview account-fact totals. The aggregate
// read runs against the migrated SQLite schema through the real store, so the
// CASE WHEN / SUM / COALESCE expression and its four scanned counts are
// exercised end to end.

import (
	"context"
	"testing"

	"bashart/backend/capability/identity/api"
)

func TestSQLite_OverviewTotalsCountsByStatusAndRole(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()

	empty, err := s.OverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals on empty store: %v", err)
	}
	if empty != (api.UserOverviewTotals{}) {
		t.Fatalf("empty totals = %+v, want all zeros", empty)
	}

	admin := sqliteUser("u1", "alice", "alice@example.com")
	admin.Role = "admin"
	active := sqliteUser("u2", "bob", "bob@example.com")
	disabled := sqliteUser("u3", "carol", "carol@example.com")
	disabled.Status = "disabled"
	for _, user := range []api.User{admin, active, disabled} {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("seed %s: %v", user.ID, err)
		}
	}

	totals, err := s.OverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals: %v", err)
	}
	if totals.TotalUsers != 3 || totals.ActiveUsers != 2 || totals.DisabledUsers != 1 || totals.Admins != 1 {
		t.Fatalf("totals = %+v, want total 3 active 2 disabled 1 admins 1", totals)
	}
}

func TestSQLite_OverviewTotalsCountsAnInactiveAdminSeparately(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()

	disabledAdmin := sqliteUser("u1", "root", "root@example.com")
	disabledAdmin.Role = "admin"
	disabledAdmin.Status = "disabled"
	activeMember := sqliteUser("u2", "dave", "dave@example.com")
	if err := s.Create(ctx, disabledAdmin); err != nil {
		t.Fatalf("seed disabled admin: %v", err)
	}
	if err := s.Create(ctx, activeMember); err != nil {
		t.Fatalf("seed active member: %v", err)
	}

	totals, err := s.OverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals: %v", err)
	}
	// A disabled administrator is counted in TotalUsers and DisabledUsers but not
	// in Admins: the overview admin strip counts active administrators only.
	if totals.TotalUsers != 2 || totals.ActiveUsers != 1 || totals.DisabledUsers != 1 || totals.Admins != 0 {
		t.Fatalf("totals = %+v, want total 2 active 1 disabled 1 admins 0", totals)
	}
}
