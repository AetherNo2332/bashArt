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
	// ErrChannelNotFound covers a channel id that is not in the manifest
	// catalog or has no persisted configuration.
	ErrChannelNotFound = errclass.NewError(errclass.ClassNotFound, "payment.channel_not_found", "channel not found")
	// ErrConfigInvalid is a channel-configuration or settings field that fails
	// validation: an unknown field, a value outside a select's options, a
	// close-after-minutes outside the manifest expiry policy, a missing required
	// field on enable, or an unsupported currency/rate.
	ErrConfigInvalid = errclass.NewError(errclass.ClassInvalid, "payment.config_invalid", "configuration invalid")
	// ErrUnsupportedOperation is an operation a channel's manifest declares it
	// does not support (for example closing a channel without close_order, or
	// querying one without query_order).
	ErrUnsupportedOperation = errclass.NewError(errclass.ClassInvalid, "payment.unsupported_operation", "channel does not support this operation")
	// ErrVersionConflict is a configuration write that lost a concurrent race
	// on the channel's current version.
	ErrVersionConflict = errclass.NewError(errclass.ClassConflict, "payment.version_conflict", "configuration version conflict")
	// ErrReconciliationRunning is returned by a claim while another live lease
	// still holds the day's run: a concurrent reconciliation must not compute a
	// second batch or overwrite the in-flight run. It conflicts with the current
	// run state, so it carries ClassConflict (HTTP 409).
	ErrReconciliationRunning = errclass.NewError(errclass.ClassConflict, "payment.reconciliation_running", "reconciliation run already in progress")
	// ErrReconciliationFenced is returned when a finish/fail write presents a
	// claim whose run id or attempt count no longer matches the row: an earlier
	// claim lost the lease to a takeover, and its terminal write must not cover
	// the newer attempt. It is a state conflict (HTTP 409).
	ErrReconciliationFenced = errclass.NewError(errclass.ClassConflict, "payment.reconciliation_fenced", "reconciliation claim lost the run lease")
)
