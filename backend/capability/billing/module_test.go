package billing

import (
	"testing"

	"bashart/backend/capability/billing/api/contracttest"
)

// TestBillingContract runs the api/contracttest suite against the wired module.
// Run is generic so this file never has to name api.Deps: ports declared in
// api/deps.go may only be referenced by assembly/, module.go and api/**
// (guard G3), and a root-level test is none of those.
func TestBillingContract(t *testing.T) {
	contracttest.Run(t, New)
}
