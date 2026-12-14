// Package audit is the administrative audit capability. The domain root is a
// thin aggregate: it wires the journal invariant and exposes nothing else.
package audit

import "bashart/backend/capability/audit/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Recorder = api.Recorder
	Entry    = api.Entry
	Filter   = api.Filter
)

const (
	MaxPageLimit     = api.MaxPageLimit
	DefaultPageLimit = api.DefaultPageLimit
)
