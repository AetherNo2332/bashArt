package api

import "errors"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto stable status codes through foundation/errclass. A failure that is
// not one of these is a wiring or driver problem and stays internal.
var (
	// ErrInvalidRequest covers malformed input: a missing field, an unknown
	// capability, a multiplier above 1<<40 or a body above the size cap.
	ErrInvalidRequest = errors.New("billing: invalid request")
	// ErrInsufficientCredits covers every "the user cannot pay for that"
	// outcome: a reserve above the available balance, a token supplement the
	// available balance cannot cover, and a per_second/fixed (or operator-
	// declared) settlement above its charge limit. A token settlement that
	// exceeds its limit is truncated to the limit instead of failing.
	ErrInsufficientCredits = errors.New("billing: insufficient credits")
	// ErrRefundExceeds is the cumulative refund invariant:
	// refunded + amount <= reserved - actual.
	ErrRefundExceeds = errors.New("billing: refund exceeds the held remainder")
	// ErrIllegalTransition is returned by the order state machine for any
	// transition the matrix does not allow.
	ErrIllegalTransition = errors.New("billing: illegal order transition")
	// ErrNotFound covers an unknown order, product, payment order or code.
	ErrNotFound = errors.New("billing: not found")
	// ErrLimitExceeded covers the size and count caps: too many active
	// payment orders, a redeem batch above 5000, a page above its limit.
	ErrLimitExceeded = errors.New("billing: limit exceeded")
	// ErrSignatureInvalid is a provider callback whose signature does not
	// match; it is never retried and never credited.
	ErrSignatureInvalid = errors.New("billing: notification signature invalid")
	// ErrStoreUnavailable wraps every persistence failure so callers never
	// parse SQL driver strings to decide what happened.
	ErrStoreUnavailable = errors.New("billing: store unavailable")
)
