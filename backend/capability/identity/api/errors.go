// axis: none

package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto HTTP statuses through foundation/errclass. Each sentinel is built
// through errclass so its class and stable code survive every wrap; the set is
// deliberately small: every subpackage wraps one of these instead of inventing
// its own.
var (
	// ErrInvalid is a malformed or boundary-violating request (password too
	// long, unregistered purpose, tampered grant token, bad avatar).
	ErrInvalid = errclass.NewError(errclass.ClassInvalid, "identity.invalid", "identity: invalid request")
	// ErrUnauthenticated is a failed credential check, a missing/expired
	// session or a verification code that did not match. It is intentionally
	// uniform so login cannot be used to enumerate accounts.
	ErrUnauthenticated = errclass.NewError(errclass.ClassUnauthenticated, "identity.unauthenticated", "identity: unauthenticated")
	// ErrDenied is a fail-closed authorization or policy decision (cross
	// owner, capability escalation, suspended account, OAuth bootstrap gate,
	// replayed worker grant).
	ErrDenied = errclass.NewError(errclass.ClassDenied, "identity.denied", "identity: denied")
	// ErrConflict is a uniqueness violation (username, email or an identity
	// that is already linked to another account).
	ErrConflict = errclass.NewError(errclass.ClassConflict, "identity.conflict", "identity: conflict")
	// ErrRateLimited is a verification throttle hit.
	ErrRateLimited = errclass.NewError(errclass.ClassRateLimited, "identity.rate_limited", "identity: rate limited")
	// ErrUnavailable is a persistence or upstream failure.
	ErrUnavailable = errclass.NewError(errclass.ClassUnavailable, "identity.unavailable", "identity: unavailable")
)
