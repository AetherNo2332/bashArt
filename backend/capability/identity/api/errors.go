package api

import "errors"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto HTTP statuses through foundation/errclass. The set is deliberately
// small: every subpackage wraps one of these instead of inventing its own.
var (
	// ErrInvalid is a malformed or boundary-violating request (password too
	// long, unregistered purpose, tampered grant token, bad avatar).
	ErrInvalid = errors.New("identity: invalid request")
	// ErrUnauthenticated is a failed credential check, a missing/expired
	// session or a verification code that did not match. It is intentionally
	// uniform so login cannot be used to enumerate accounts.
	ErrUnauthenticated = errors.New("identity: unauthenticated")
	// ErrDenied is a fail-closed authorization or policy decision (cross
	// owner, capability escalation, suspended account, OAuth bootstrap gate,
	// replayed worker grant).
	ErrDenied = errors.New("identity: denied")
	// ErrConflict is a uniqueness violation (username, email or an identity
	// that is already linked to another account).
	ErrConflict = errors.New("identity: conflict")
	// ErrRateLimited is a verification throttle hit.
	ErrRateLimited = errors.New("identity: rate limited")
	// ErrUnavailable is a persistence or upstream failure.
	ErrUnavailable = errors.New("identity: unavailable")
)
