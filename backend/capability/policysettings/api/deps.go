package api

import (
	"context"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Values is the persistence port this capability needs and does not own: it is
// declared here, implemented by capability/policysettings/store and injected by
// assembly/, so the domain never imports its own adapter.
//
// Set and Seed are the only writes: Set is the optimistic-concurrency write an
// administrator performs and runs its audit append inside the same transaction;
// Seed inserts a missing default without touching an existing row and never
// audits. A second instance reads either write immediately.
type Values interface {
	Get(ctx context.Context, key string) (Setting, bool, error)
	Set(ctx context.Context, setting Setting, expectedRevision int64, then func(tx.Tx) error) (Setting, error)
	Seed(ctx context.Context, setting Setting) (bool, error)
	Snapshot(ctx context.Context, keys []string) (map[string]Setting, error)
}

// Deps is the complete dependency statement of the capability: the persistence
// port, the audit recorder every governance write must reach, the optional
// extra key definitions supplied at construction time, and the injected clock.
type Deps struct {
	// Values is the required persistence port.
	Values Values
	// Now is injected so created_at / updated_at are deterministic in tests.
	Now func() time.Time
	// NewID mints the request/trace correlation id of an audited Set. When nil
	// the audit journal's freshly minted entry id becomes the request id, so no
	// governance row is ever written without a correlation key.
	NewID func() (string, error)
	// Audit is required: a settings write that cannot record who changed it must
	// fail closed at construction, not write an unattributed row. The sink is
	// foundation's one-method view of capability/audit's Recorder.
	Audit auditmodel.Sink
	// Keys are extra key definitions merged with the built-in catalogue at
	// construction. They cannot override a built-in key.
	Keys []KeySpec
}
