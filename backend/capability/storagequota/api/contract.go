// Package api is the only public surface of capability/storagequota: the one
// storage-capacity axis contract and its unique ledger. It owns the grant
// ledger, the effective/used capacity computation, the reservation/admission
// rules, the over-limit grace clock and the user/admin read models. Object
// bytes, resource metadata, prices and orders stay in other capabilities.
//
// The contract is narrow ports (one capability axis each) plus plain value
// types. Multi-instance state is never a field of an implementation: every
// mutable fact lives behind a port injected by the composition root.
package api

import (
	"context"
	"time"
)

// StorageOverLimitGracePeriod is the fixed write grace after a user first goes
// over their effective grant. Writes stay allowed during the window so the
// user can free space; after it they are refused.
const StorageOverLimitGracePeriod = 7 * 24 * time.Hour

// DefaultBaseBytes is the finite base grant of a user with no policy-injected
// base and no active grant ledger row. Effective capacity = this base + the
// bytes of every active ledger row (not revoked, started, not expired). A
// fresh account keeps this finite default; it is never unlimited. The value
// mirrors the legacy default StoredFileGB=20 so a fresh account can still
// upload while policies are not yet injected.
const DefaultBaseBytes int64 = 20 << 30

// DailyUploadBudgetBytes is the default per-account per-UTC-day upload budget.
// It is an advisory default; assembly may inject a policy value through the
// quota subpackage construction.
const DailyUploadBudgetBytes int64 = 20 << 30

// ReservationTTL is how long an uncommitted upload reservation stays live.
const ReservationTTL = 90 * time.Minute

// MaxGrantDays caps an issued grant's validity window; zero means permanent.
const MaxGrantDays int64 = 3650

// DefaultGracePeriodDays is the built-in over-limit grace window (days) when no
// policy row is configured. It mirrors the legacy hard-coded 7-day window.
const DefaultGracePeriodDays = 7

// DefaultDailyUploadBytes is the built-in per-account per-UTC-day upload budget
// carried by the default policy. It equals DailyUploadBudgetBytes.
const DefaultDailyUploadBytes int64 = 20 << 30

// DefaultMaxUploadBytes is the built-in single-file upload ceiling carried by
// the default policy (50 MiB, the legacy backend single-file limit).
const DefaultMaxUploadBytes int64 = 50 << 20

// DefaultMaxUserBytes caps one account's effective capacity. 1 PiB is the
// legacy ceiling; a fresh account never reads as unlimited.
const DefaultMaxUserBytes int64 = 1 << 50

// MaxGracePeriodDays bounds a configured grace window so a bad value cannot
// hold a write open for the life of the process.
const MaxGracePeriodDays = 365

// Grant source vocabulary of the user_storage_grants ledger.
const (
	// GrantSourceAdmin marks an administrator-issued manual grant.
	GrantSourceAdmin = "admin"
	// GrantSourcePayment marks a grant issued by a completed payment order.
	GrantSourcePayment = "payment"
)

// QuotaStatus is the read model of the quota invariant. ReadOnly reports the
// write-admission verdict once the grace window has expired; the actual
// read-only interception (GET/HEAD/OPTIONS/DELETE exemptions) belongs to the
// HTTP layer / assembly, not to this package.
type QuotaStatus struct {
	UserID           string    `json:"user_id"`
	UsedBytes        int64     `json:"used_bytes"`
	ReservedBytes    int64     `json:"reserved_bytes"`
	EffectiveBytes   int64     `json:"effective_bytes"`
	BaseBytes        int64     `json:"base_bytes"`
	DailyUsedBytes   int64     `json:"daily_used_bytes"`
	DailyBudgetBytes int64     `json:"daily_budget_bytes"`
	OverLimitSince   time.Time `json:"over_limit_since"`
	OverLimit        bool      `json:"over_limit"`
	GraceExpired     bool      `json:"grace_expired"`
	ReadOnly         bool      `json:"read_only"`
}

// StorageGrant is one row of the multi-row storage-grant ledger. Effective account
// capacity is the base grant plus the bytes of every active row: revoked_at
// is NULL, starts_at has passed, and expires_at is NULL (permanent) or in the
// future. A zero ExpiresAt means permanent; a zero RevokedAt means active.
type StorageGrant struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	Source         string    `json:"source"`
	PaymentOrderID string    `json:"payment_order_id"`
	ProductID      string    `json:"product_id"`
	ProductName    string    `json:"product_name"`
	Bytes          int64     `json:"bytes"`
	DurationDays   int64     `json:"duration_days"`
	StartsAt       time.Time `json:"starts_at"`
	ExpiresAt      time.Time `json:"expires_at"`
	RevokedAt      time.Time `json:"revoked_at"`
	RevokedBy      string    `json:"revoked_by"`
	RevokeReason   string    `json:"revoke_reason"`
	ReferenceKey   string    `json:"reference_key"`
	Note           string    `json:"note"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

// IssueGrantRequest is the ledger issuance request. Bytes must be positive;
// DurationDays 0 means a permanent grant, otherwise the validity window is
// that many days from issuance. ReferenceKey is an optional idempotency key:
// a non-empty key that already exists refuses the duplicate issuance instead
// of writing a second row.
//
// PaymentOrderID / ProductID / ProductName are the payment order and product
// snapshot carried on a payment-issued grant (Source=payment): the order id
// and the product id/name at settlement time. They are stored verbatim,
// defaulting to the empty string on admin issuance.
// seam: storagequota/grant / 账本发行请求（handler 由本地 wire body 投影构造），不出 wire
type IssueGrantRequest struct {
	UserID         string
	Source         string
	PaymentOrderID string
	ProductID      string
	ProductName    string
	Bytes          int64
	DurationDays   int64
	// StartsAt optionally overrides the grant effective-from instant; the zero
	// value means "now" at issuance.
	StartsAt     time.Time
	Note         string
	ReferenceKey string
	CreatedBy    string
}

// AdminStorageOverview is the per-user admin storage read model: usage,
// reserved bytes, effective and base capacity, the derived quota state and the
// full grant ledger. The OverLimit/OverLimitSince/GraceExpired/ReadOnly facts
// are copied from the quota Status: state computation is owned by this
// capability alone and the read side must not recompute them.
type AdminStorageOverview struct {
	UserID         string `json:"user_id"`
	UsedBytes      int64  `json:"used_bytes"`
	ReservedBytes  int64  `json:"reserved_bytes"`
	EffectiveBytes int64  `json:"effective_bytes"`
	BaseBytes      int64  `json:"base_bytes"`

	// OverLimit reports whether the account is over its effective grant.
	OverLimit bool `json:"over_limit"`
	// OverLimitSince is when the over-limit clock started; zero when it has
	// never started.
	OverLimitSince time.Time `json:"over_limit_since"`
	// GraceExpired reports whether the over-limit grace window has run out.
	GraceExpired bool `json:"grace_expired"`
	// ReadOnly follows the grace-expired verdict of the clock.
	ReadOnly bool `json:"read_only"`

	// PurchasedBytes is the sum of bytes of every active grant: revoked_at
	// NULL, starts_at has passed, expires_at NULL or in the future.
	PurchasedBytes int64 `json:"purchased_bytes"`
	// NextExpiresAt is the earliest ExpiresAt among active grants that expire;
	// zero when there is no expiring active grant.
	NextExpiresAt time.Time `json:"next_expires_at"`

	Grants []StorageGrant `json:"grants"`
}

// PlanCapacity is one plan tier in the capacity policy: the plan code maps to
// a base capacity for accounts whose resolved plan matches.
type PlanCapacity struct {
	PlanCode  string `json:"plan_code"`
	BaseBytes int64  `json:"base_bytes"`
}

// UserCapacityOverride is a per-account capacity override. BaseBytes replaces
// the plan/default base when set; MaxBytes tightens the effective ceiling when
// set. Both are optional pointers so an unset field can be told apart from a
// deliberate zero.
type UserCapacityOverride struct {
	UserID    string `json:"user_id"`
	BaseBytes *int64 `json:"base_bytes,omitempty"`
	MaxBytes  *int64 `json:"max_bytes,omitempty"`
}

// KeyStorageQuotaPolicy is the single storagequota-owned persistence key of the
// capacity policy document. The composition root registers it as one generic
// JSON document in policysettings' catalogue; defaults, normalization and
// range/identifier validation stay in capability/storagequota/policy.
const KeyStorageQuotaPolicy = "storage.quota_policy"

// StorageQuotaPolicy is the administrator-configurable capacity policy document.
// Resolution order for one account's base capacity is: per-user override →
// plan tier → DefaultBaseBytes. Effective capacity is min(MaxUserBytes, base +
// Σ active grants, per-user MaxBytes override). Zero/negative leaves are
// filled from the built-in defaults on read; the document is validated before
// it is persisted.
type StorageQuotaPolicy struct {
	DefaultBaseBytes int64                  `json:"default_base_bytes"`
	GracePeriodDays  int                    `json:"grace_period_days"`
	DailyUploadBytes int64                  `json:"daily_upload_bytes"`
	MaxUploadBytes   int64                  `json:"max_upload_bytes"`
	MaxUserBytes     int64                  `json:"max_user_bytes"`
	Plans            []PlanCapacity         `json:"plans,omitempty"`
	Overrides        []UserCapacityOverride `json:"overrides,omitempty"`
}

// Reservation is one row of upload_reservations: bytes promised but not yet
// materialised as a committed resource. UploadKey binds it to the upload it
// was made for; the registration transaction consumes the row when the bytes
// are committed.
type Reservation struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	UploadKey string    `json:"upload_key"`
	Size      int64     `json:"size"`
	Day       string    `json:"day"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// UploadReserveRequest is the identity and size of one upload being reserved.
// seam: storagequota / 上传准入字节配额预留请求，不出 HTTP wire
type UploadReserveRequest struct {
	UserID    string
	UploadKey string
	SizeBytes int64
}

// QuotaReader answers the current quota read model for one account.
type QuotaReader interface {
	// Status reports used/reserved/effective/base bytes, daily usage and the
	// grace / read-only state.
	Status(ctx context.Context, userID string) (QuotaStatus, error)
}

// GrantReader is the caller-owned storage-grant ledger read port. A caller may
// only read its own ledger; administrator reads go through GrantAdmin.
type GrantReader interface {
	// ListMyGrants lists the caller's own ledger rows, newest first.
	ListMyGrants(ctx context.Context, userID string) ([]StorageGrant, error)
}

// GrantAdmin owns the administrator storage-grant ledger writes and the
// per-user admin storage read model. Issuance records one ledger row; it never
// rewrites a previous row (a re-issue adds a new row). Revocation marks an
// active row revoked; it does not delete the row.
type GrantAdmin interface {
	// StorageOverview reads one account's usage, reserved bytes, effective and
	// base capacity plus the full grant ledger.
	StorageOverview(ctx context.Context, userID string) (AdminStorageOverview, error)
	// IssueGrant writes one ledger row. The source is GrantSourceAdmin on the
	// admin path; payment issuance reuses the same port with
	// GrantSourcePayment and an idempotency ReferenceKey.
	IssueGrant(ctx context.Context, req IssueGrantRequest) (StorageGrant, error)
	// RevokeGrant revokes one active row owned by userID. A missing/foreign
	// row is ErrNotFound; an already-revoked row is an idempotent no-op.
	RevokeGrant(ctx context.Context, userID, grantID, revokedBy, reason string) error
	// RevokeGrantByReference reclaims the row issued under one reference key
	// (the payment seam uses "payment:<orderID>"). It is the refund/expiry
	// reclaim entry: a repeat call against the same key is an idempotent
	// no-op; a missing key is ErrNotFound; a row whose source is not
	// GrantSourcePayment is refused with ErrInvalidInput because admin grants
	// revoke through the by-id path. The row is never deleted. An already
	// expired row is still marked revoked so the reclaim is recorded; the
	// effective read model already excludes it by time.
	RevokeGrantByReference(ctx context.Context, referenceKey, revokedBy, reason string) error
}

// ReservationBooker owns the upload admission and the reservation/usage
// lifecycle: reserve before bytes move, commit when the bytes land, release
// when the upload is cancelled or fails, and reclaim when a committed
// resource is deleted.
type ReservationBooker interface {
	// ReserveUpload checks quota and records one reservation before bytes move.
	// It is idempotent on (user_id, upload_key): a live reservation of the same
	// size is returned unchanged, a live reservation of another size is
	// ErrInvalidInput, and an expired one is released and replaced.
	ReserveUpload(ctx context.Context, req UploadReserveRequest) (Reservation, error)
	// ReleaseUpload releases the reservation of an upload that will not be
	// completed (cancel, failure, expiry sweep). Releasing an absent
	// reservation is a no-op.
	ReleaseUpload(ctx context.Context, userID, uploadKey string) error
	// CommitUpload consumes the live reservation of (user_id, upload_key) and
	// adds sizeBytes to the committed used counter, maintaining the over-limit
	// clock. A missing reservation is not an error: the used counter still
	// moves.
	CommitUpload(ctx context.Context, userID, uploadKey string, sizeBytes int64) error
	// ReclaimUsed subtracts sizeBytes reclaimed by a committed resource being
	// deleted and clears the grace clock once the account is back within its
	// effective grant. The subtraction is clamped at zero.
	ReclaimUsed(ctx context.Context, userID string, sizeBytes int64) error
}

// StorageQuotaPolicyAdmin owns the administrator read/write path for the capacity policy
// document. Reads return the policy plus its revision; writes are CAS: a
// stale expected revision is ErrRevisionConflict, an out-of-range document is
// ErrInvalidPolicy.
type StorageQuotaPolicyAdmin interface {
	// GetPolicy reads the current policy document and its revision.
	GetPolicy(ctx context.Context) (StorageQuotaPolicy, int64, error)
	// SavePolicy validates, normalizes and persists one policy document under
	// CAS, returning the new revision.
	SavePolicy(ctx context.Context, actorID string, policy StorageQuotaPolicy, expectedRevision int64) (int64, error)
	// ResetPolicy restores the built-in default policy under CAS, returning the
	// new revision.
	ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}
