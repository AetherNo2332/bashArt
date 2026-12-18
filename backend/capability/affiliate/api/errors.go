package api

import "errors"

// Error classification of capability/affiliate. Callers branch on these
// sentinels; messages are never parsed.
var (
	// ErrInvalidRequest is a caller mistake (blank code, self-bind, rebind to
	// another promoter, malformed commission request).
	ErrInvalidRequest = errors.New("affiliate: invalid request")
	// ErrNotFound means the affiliate code has no profile owner.
	ErrNotFound = errors.New("affiliate: not found")
	// ErrStoreUnavailable wraps any persistence, policy or ledger failure.
	ErrStoreUnavailable = errors.New("affiliate: unavailable")
)