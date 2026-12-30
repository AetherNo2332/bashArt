// axis: identity.api.policy | root: IdentityPolicy

package api

import "context"

// KeyIdentityPolicy is the system_settings key of the identity capability's
// own rate-limit strategy document. One JSON object carries the four
// authentication throttle limits; the capability owns the defaults, validation
// and semantics, while policysettings only persists the row.
const KeyIdentityPolicy = "identity.policy"

// Identity rate-limit bounds and defaults. They mirror the legacy
// request-group policy defaults so an unpinned deployment behaves as before.
const (
	MinIdentityRateLimit int64 = 1
	MaxIdentityRateLimit int64 = 999999

	DefaultRegisterPerHour           int64 = 30
	DefaultEmailCodePerHour          int64 = 60
	DefaultLoginIPPerTenMinutes      int64 = 50
	DefaultLoginAccountPerTenMinutes int64 = 10
)

// IdentityPolicy is the administrator-configurable authentication rate-limit
// policy document. Each leaf is the maximum number of requests allowed in its
// window, inclusive, within [MinIdentityRateLimit, MaxIdentityRateLimit].
type IdentityPolicy struct {
	RegisterPerHour           int64 `json:"register_per_hour"`
	EmailCodePerHour          int64 `json:"email_code_per_hour"`
	LoginIPPerTenMinutes      int64 `json:"login_ip_per_ten_minutes"`
	LoginAccountPerTenMinutes int64 `json:"login_account_per_ten_minutes"`
}

// IdentityPolicyAdmin owns the administrator read/write path for the identity
// rate-limit policy document. Reads return the policy plus its revision;
// writes are CAS: a stale expected revision is ErrConflict, an out-of-range
// document is ErrInvalid.
type IdentityPolicyAdmin interface {
	// GetPolicy reads the current policy document and its revision.
	GetPolicy(ctx context.Context) (IdentityPolicy, int64, error)
	// SavePolicy validates, normalizes and persists one policy document under
	// CAS, returning the new revision.
	SavePolicy(ctx context.Context, actorID string, policy IdentityPolicy, expectedRevision int64) (int64, error)
	// ResetPolicy restores the built-in default policy under CAS, returning the
	// new revision.
	ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}
