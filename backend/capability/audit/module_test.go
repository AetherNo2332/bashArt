package audit

import (
	"testing"

	"bashart/backend/capability/audit/api/contracttest"
)

// TestAuditContract runs the api/contracttest suite against the wired module.
// The closure types come through contracttest aliases: ports declared in
// api/deps.go may only be referenced by assembly/, module.go and api/**
// (guard G3), and a root-level test is none of those.
func TestAuditContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Recorder, error) {
		return New(deps)
	})
}
