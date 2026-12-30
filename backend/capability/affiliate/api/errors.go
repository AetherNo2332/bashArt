// axis: none

package api

import "bashart/backend/foundation/errclass"

// Error classification of capability/affiliate. Callers branch on these
// sentinels with errors.Is; messages are never parsed. Every sentinel is built
// through errclass so the surface can read a stable class and code from a
// wrapped error instead of an empty string.
var (
	// ErrInvalidRequest is a caller mistake (blank code, self-bind, rebind to
	// another promoter, malformed commission request).
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "affiliate.invalid", "invalid request")
	// ErrNotFound means the affiliate code has no profile owner.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "affiliate.not_found", "not found")
	// ErrStoreUnavailable wraps any persistence, policy or ledger failure.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "affiliate.unavailable", "store unavailable")
	// ErrForbidden means the caller fails the affiliate eligibility gate
	// (disabled policy, or an unapproved account in assigned mode).
	ErrForbidden = errclass.NewError(errclass.ClassDenied, "affiliate.forbidden", "affiliate access forbidden")
)
