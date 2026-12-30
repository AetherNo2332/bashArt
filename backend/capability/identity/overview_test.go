package identity

import (
	"context"
	"testing"

	"bashart/backend/capability/identity/api"
)

// TestOverview_ProjectsAccountTotals pins the module overview reader: it
// aggregates identity's own users facts — total, active, disabled and active
// administrator counts — and an empty account table reports explicit zeros.
func TestOverview_ProjectsAccountTotals(t *testing.T) {
	ctx := context.Background()
	module, b := newModuleForTest(t)

	empty, err := module.UserOverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals on an empty store: %v", err)
	}
	if empty != (api.UserOverviewTotals{}) {
		t.Fatalf("empty totals = %+v, want all zeros", empty)
	}

	if _, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
		t.Fatalf("register alice: %v", err)
	}
	bob, err := module.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}

	aliceID := ""
	b.mu.Lock()
	for id, user := range b.users {
		if user.Username == "alice" {
			aliceID = id
		}
	}
	b.mu.Unlock()

	totals, err := module.UserOverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals: %v", err)
	}
	if totals.TotalUsers != 2 || totals.ActiveUsers != 2 || totals.DisabledUsers != 0 || totals.Admins != 1 {
		t.Fatalf("totals = %+v, want total 2 active 2 disabled 0 admins 1", totals)
	}

	if err := module.Disable(ctx, aliceID, bob.UserID); err != nil {
		t.Fatalf("disable bob: %v", err)
	}

	totals, err = module.UserOverviewTotals(ctx)
	if err != nil {
		t.Fatalf("overview totals after disable: %v", err)
	}
	if totals.TotalUsers != 2 || totals.ActiveUsers != 1 || totals.DisabledUsers != 1 || totals.Admins != 1 {
		t.Fatalf("totals after disable = %+v, want total 2 active 1 disabled 1 admins 1", totals)
	}
}
