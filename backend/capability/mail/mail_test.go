package mail

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/api/contracttest"
)

// TestMailContract runs the api/contracttest suite against the wired module.
// Run is generic so this file never has to name api.Deps: ports declared in
// api/deps.go may only be referenced by assembly/, module.go and api/**
// (guard G3), and a root-level test is none of those.
func TestMailContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (api.Mail, error) {
		return New(deps)
	})
}

func TestNew_ValidatesEveryRequiredPort(t *testing.T) {
	if _, err := New(contracttest.NewFixture().Deps()); err != nil {
		t.Fatalf("valid fixture rejected: %v", err)
	}
	if _, err := New(contracttest.Deps{}); err == nil {
		t.Fatal("empty deps accepted")
	}
	fixture := contracttest.NewFixture()
	deps := fixture.Deps()
	deps.Store = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil Store accepted")
	}
	deps = fixture.Deps()
	deps.Lease = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil Lease accepted")
	}
	deps = fixture.Deps()
	deps.Whitelist = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil Whitelist accepted")
	}
	deps = fixture.Deps()
	deps.NewID = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil NewID accepted")
	}
}

func TestSweep_DeletesUnderTheLeaseAndSkipsWhenHeld(t *testing.T) {
	fixture := contracttest.NewFixture()
	module, err := New(fixture.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	deleted, skipped, err := module.Sweep(context.Background(), fixture.Now)
	if err != nil || skipped || deleted != fixture.Store.PurgeRows {
		t.Fatalf("sweep = (%d, %v, %v); want (%d, false, nil)", deleted, skipped, err, fixture.Store.PurgeRows)
	}
	if len(fixture.Store.Purged) != 1 || !fixture.Store.Purged[0].Equal(fixture.Now.Add(-90*24*time.Hour)) {
		t.Fatalf("purged = %v", fixture.Store.Purged)
	}
	if fixture.Lease.Releases != 1 {
		t.Fatalf("lease releases = %d, want 1", fixture.Lease.Releases)
	}

	fixture.Lease.Held = true
	deleted, skipped, err = module.Sweep(context.Background(), fixture.Now)
	if err != nil || !skipped || deleted != 0 {
		t.Fatalf("sweep with held lease = (%d, %v, %v); want (0, true, nil)", deleted, skipped, err)
	}
	if len(fixture.Store.Purged) != 1 {
		t.Fatalf("purge ran while the lease was held: %d calls", len(fixture.Store.Purged))
	}
}