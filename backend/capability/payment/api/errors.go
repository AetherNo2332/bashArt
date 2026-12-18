package api

import "errors"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto stable status codes through foundation/errclass. A failure that is
// not one of these is a wiring or driver problem and stays internal.
var (
	// ErrInvalidRequest covers malformed input: a missing field, an unknown
	// product kind, a body above the size cap or a callback failing evidence.
	ErrInvalidRequest = errors.New("payment: invalid request")
	// ErrIllegalTransition is returned by the order state machine for any
	// transition the matrix does not allow.
	ErrIllegalTransition = errors.New("payment: illegal order transition")
	// ErrNotFound covers an unknown product or payment order.
	ErrNotFound = errors.New("payment: not found")
	// ErrLimitExceeded covers the size and count caps: too many active payment
	// orders, a reconciliation above the export row cap.
	ErrLimitExceeded = errors.New("payment: limit exceeded")
	// ErrSignatureInvalid is a provider callback whose signature does not
	// match; it is never retried and never credited.
	ErrSignatureInvalid = errors.New("payment: notification signature invalid")
	// ErrGatewayUnavailable is a provider call that could not be made or did not
	// answer: no provider adapter is wired, or the upstream transport failed. It
	// is the fail-closed answer of an administrator query/close, so an unknown
	// provider state is never mistaken for "not paid" and never closes an order
	// that the channel may have collected.
	ErrGatewayUnavailable = errors.New("payment: provider unavailable")
	// ErrStoreUnavailable wraps every persistence failure so callers never
	// parse SQL driver strings to decide what happened.
	ErrStoreUnavailable = errors.New("payment: store unavailable")
)
