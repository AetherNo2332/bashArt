// axis: storagequota.grant | root: T

// Package grant owns the storage-grant ledger read-model rules: the four-state
// lifecycle derivation and the active-grant summary (purchased bytes, next
// expiry). It is a pure function of its input — zero ports, zero IO, zero
// state — so the same numbers come out of a unit test and out of production.
package grant

import (
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/grant/internal"
)

// State is the derived lifecycle state of one grant ledger row.
type State = internal.State

const (
	StateActive     = internal.StateActive
	StateRevoked    = internal.StateRevoked
	StateExpired    = internal.StateExpired
	StateNotStarted = internal.StateNotStarted
)

// Deps is intentionally empty: the grant read-model rules need no external
// capability. The struct exists because every invariant subpackage is
// constructed through New(Deps) and validated by the assembly step, never by a
// global.
type Deps struct{}

// T is the grant facade. It is stateless and safe for concurrent use.
type T struct{}

// New freezes the (empty) dependency statement.
func New(deps Deps) (*T, error) { return &T{}, nil }

// State derives one grant's lifecycle state at now.
func (t *T) State(g api.StorageGrant, now time.Time) State {
	return internal.DeriveState(g, now)
}

// IsActive reports whether the row counts toward the effective capacity.
func (t *T) IsActive(g api.StorageGrant, now time.Time) bool {
	return internal.IsActive(g, now)
}

// Summary returns the bytes of every active grant and the earliest ExpiresAt
// among active grants that expire; a zero time means no expiring active grant.
func (t *T) Summary(grants []api.StorageGrant, now time.Time) (int64, time.Time) {
	return internal.Summary(grants, now)
}
