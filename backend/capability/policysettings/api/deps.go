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

// RowRemover deletes one system_settings row and runs the audit callback in
// the same transaction. It backs the appearance reset axis only: the general
// Values port stays read / write-set, and the public Store contract never
// exposes a delete verb on the dynamic switches.
type RowRemover interface {
	Delete(ctx context.Context, key string, then func(tx.Tx) error) error
}

// CredentialCodec seals and opens one platform credential at rest. The
// composition root wires it over foundation/credential (enc:v1: AES-GCM); the
// capability never implements the cipher itself. A nil codec means no plaintext
// secret may be written: a submission carrying one fails closed, and a sealed
// credential already stored cannot be opened for the runtime view.
type CredentialCodec interface {
	// Seal encrypts plaintext under the codec's key. association binds the
	// token to its field/domain; Open must receive the same value.
	Seal(association, plaintext string) (string, error)
	// Open authenticates and decrypts one sealed token produced by Seal.
	Open(association, sealed string) (string, error)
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
	// CredentialCodec seals platform storage credentials at rest. Optional: when
	// nil the platform storage write axis rejects plaintext secrets fail-closed.
	CredentialCodec CredentialCodec
	// Keys are extra key definitions merged with the built-in catalogue at
	// construction. They cannot override a built-in key.
	Keys []KeySpec
	// Reset is the optional reset persistence port. When nil the appearance
	// reset axis fails closed with ErrStoreUnavailable instead of deleting a
	// row through a half-wired store.
	Reset RowRemover
}
