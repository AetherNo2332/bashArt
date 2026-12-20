package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto stable status codes through foundation/errclass. A failure that is
// not one of these is a wiring or driver problem and stays internal. Every
// sentinel is built through errclass so errclass.Code and errclass.ClassOf
// classify a wrapped error instead of returning an empty code.
var (
	// ErrInvalidRequest covers malformed input: a missing field, an unknown
	// product kind, a body above the size cap or a callback failing evidence.
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "payment.invalid_request", "invalid request")
	// ErrIllegalTransition is returned by the order state machine for any
	// transition the matrix does not allow. It conflicts with the current
	// order state, so it carries ClassConflict (HTTP 409) rather than the
	// ClassInvalid used for malformed input.
	ErrIllegalTransition = errclass.NewError(errclass.ClassConflict, "payment.illegal_transition", "illegal order transition")
	// ErrNotFound covers an unknown product or payment order.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "payment.not_found", "not found")
	// ErrLimitExceeded covers the size and count caps: too many active payment
	// orders, a reconciliation above the export row cap.
	ErrLimitExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "payment.limit_exceeded", "limit exceeded")
	// ErrSignatureInvalid is a provider callback whose signature does not
	// match; it is never retried and never credited. It is an untrustworthy
	// callback input that the surface refuses as a bad request (HTTP 400),
	// not a state conflict, so it carries ClassInvalid.
	ErrSignatureInvalid = errclass.NewError(errclass.ClassInvalid, "payment.signature_invalid", "notification signature invalid")
	// ErrGatewayUnavailable is a provider call that could not be made or did not
	// answer: no provider adapter is wired, or the upstream transport failed. It
	// is the fail-closed answer of an administrator query/close, so an unknown
	// provider state is never mistaken for "not paid" and never closes an order
	// that the channel may have collected.
	ErrGatewayUnavailable = errclass.NewError(errclass.ClassUnavailable, "payment.provider_unavailable", "provider unavailable")
	// ErrStoreUnavailable wraps every persistence failure so callers never
	// parse SQL driver strings to decide what happened.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "payment.unavailable", "store unavailable")
)
