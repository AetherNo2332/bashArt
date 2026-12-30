package api

import (
	"context"
	"time"
)

// Store is the persistence port for the three owned tables:
// user_storage_grants (ledger), user_storage_states (used counter + grace
// clock) and upload_reservations (admission promises). The adapter lives in
// the store/ subpackage and is wired by assembly; capability code never sees
// the database handle.
//
// The used counter is the gross committed-usage counter. The net quota
// caliber (resources bound to a user-scope OSS location are excluded) is
// applied at read time by the State query; the over-limit mark/clear SQL
// follows the same net caliber.
type Store interface {
	// Reservations
	InsertReservation(ctx context.Context, r Reservation) error
	Reservation(ctx context.Context, userID, uploadKey string) (Reservation, error)
	// ReleaseReservation deletes the reservation row of one upload identity and
	// returns the deleted row (ErrNotFound when there was nothing to release).
	ReleaseReservation(ctx context.Context, userID, uploadKey string) (Reservation, error)
	// Usage sums the live reservations: reserved bytes across every day, and
	// the current UTC day's total for the upload budget.
	Usage(ctx context.Context, userID, day string, now time.Time) (reserved, daily int64, err error)
	// State reads the net used bytes, the active grant ledger bytes (extra
	// capacity on top of the base grant) and the over-limit start.
	State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error)

	// Grants
	ListGrants(ctx context.Context, userID string) ([]StorageGrant, error)
	// InsertGrant appends one ledger row. A non-empty ReferenceKey that
	// already exists returns ErrGrantReferenceKeyTaken; no second row is written.
	InsertGrant(ctx context.Context, g StorageGrant) error
	// RevokeGrant revokes one active row owned by userID. A missing/foreign row
	// is ErrNotFound; an already-revoked row is an idempotent no-op.
	RevokeGrant(ctx context.Context, userID, grantID, revokedBy, reason string, now time.Time) error
	// RevokeGrantByReference revokes the row carrying one reference_key. A
	// missing key is ErrNotFound; a non-payment source row is ErrInvalidInput;
	// an already-revoked row is an idempotent no-op. The row is retained.
	RevokeGrantByReference(ctx context.Context, referenceKey, revokedBy, reason string, now time.Time) error

	// Usage counter
	// CommitUsage adds sizeBytes to the used counter and starts the over-limit
	// clock on the first breach; it returns the recorded over-limit start.
	CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error)
	// ReclaimUsage subtracts sizeBytes (clamped at zero) and clears the grace
	// clock once the account is back within its effective grant.
	ReclaimUsage(ctx context.Context, userID string, size int64, now time.Time) error
}

// UsageExclusion supplies bytes that must be kept out of the account quota net
// caliber: ready resources bound to the caller's own (user-scope) OSS location.
// The resources and storage_locations tables are owned by assets; this narrow
// port keeps storagequota from reading another domain's tables directly (R6).
// A nil exclusion treats the excluded bytes as zero.
type UsageExclusion interface {
	UserScopeBoundBytes(ctx context.Context, userID string) (int64, error)
}

// PolicyStore is the persistence slice for the capacity policy document. The
// adapter is assembled by assembly over the policysettings typed settings key;
// this capability never imports that sibling's implementation (R2). A nil
// store, or a load failure, falls back to the built-in default policy.
type PolicyStore interface {
	// Load reads the current policy document and its revision. An absent row
	// reports the built-in default at revision 0.
	Load(ctx context.Context) (StorageQuotaPolicy, int64, error)
	// Save persists one normalized, validated policy under CAS.
	Save(ctx context.Context, actorID string, policy StorageQuotaPolicy, expectedRevision int64) (int64, error)
	// Reset restores the built-in default policy under CAS.
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps is the complete dependency statement of the storagequota capability.
// The Store port is the only mutable fact; Exclusion, Now, NewID, the policy
// reader and the plan resolver are injected because the capability never
// reads the process environment or another domain's tables itself.
type Deps struct {
	Store     Store
	Exclusion UsageExclusion
	// Now is injected so every timestamp decision is deterministic in tests.
	Now func() time.Time
	// NewID mints grant and reservation row identities.
	NewID func() (string, error)
	// Policy is the injected policy persistence port. A nil store, or a load
	// failure, falls back to the built-in default policy rather than failing
	// closed: a fresh account must still be able to upload while policies are
	// not injected.
	Policy PolicyStore
	// PlanResolver maps one account to its current plan code. A nil resolver, or
	// a resolver error, resolves the empty plan code (no plan tier match).
	PlanResolver func(ctx context.Context, userID string) (string, error)
}
