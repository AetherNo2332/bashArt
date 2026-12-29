package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is; surface/http maps
// them onto stable status codes through foundation/errclass. Every sentinel is
// built by errclass so errclass.Code and errclass.ClassOf classify a wrapped
// error instead of returning "". A failure that is not one of these is a
// wiring or driver problem and stays internal.
var (
	// ErrInvalidRequest covers malformed input: a missing field, an unknown
	// capability, a multiplier above 1<<40 or a body above the size cap.
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "billing.invalid_request", "invalid request")
	// ErrInsufficientCredits covers every "the user cannot pay for that"
	// outcome: a reserve above the available balance, a token supplement the
	// available balance cannot cover, and a per_second/fixed (or operator-
	// declared) settlement above its charge limit. A token settlement that
	// exceeds its limit is truncated to the limit instead of failing.
	ErrInsufficientCredits = errclass.NewError(errclass.ClassQuotaExceeded, "billing.insufficient_credits", "insufficient credits")
	// ErrRefundExceeds is the cumulative refund invariant:
	// refunded + amount <= reserved - actual.
	ErrRefundExceeds = errclass.NewError(errclass.ClassConflict, "billing.refund_exceeds", "refund exceeds the held remainder")
	// IllegalTransition is returned by the order state machine for any
	// transition the matrix does not allow.
	ErrIllegalTransition = errclass.NewError(errclass.ClassConflict, "billing.illegal_transition", "illegal order transition")
	// ErrRetryNotAllowed is returned by PrepareRetry when the order is not in a
	// state whose hold can be re-armed in place (settled, uncertain or
	// refunded).
	ErrRetryNotAllowed = errclass.NewError(errclass.ClassConflict, "billing.retry_not_allowed", "order retry is not allowed")
	// ErrReferenceKeyConflict is returned when an idempotent reference key was
	// recorded by an earlier call with a different body (another user, order or
	// amount). The stored row wins; the caller must not retry under the same
	// key.
	ErrReferenceKeyConflict = errclass.NewError(errclass.ClassConflict, "billing.reference_key_conflict", "reference key recorded with a different body")
	// ErrNotFound covers an unknown order or redeem code.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "billing.not_found", "not found")
	// ErrRedeemCodeExpired covers a redeem code whose batch expiry is at or
	// before the claim instant. It is a conflict with the code's current state,
	// distinct from a malformed request or an already claimed/disabled code.
	ErrRedeemCodeExpired = errclass.NewError(errclass.ClassConflict, "billing.redeem_code_expired", "redeem code expired")
	// ErrLimitExceeded covers the size and count caps: a redeem batch above
	// 5000, a page above its limit.
	ErrLimitExceeded = errclass.NewError(errclass.ClassRateLimited, "billing.limit_exceeded", "limit exceeded")
	// ErrStoreUnavailable wraps every persistence failure so callers never
	// parse SQL driver strings to decide what happened.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "billing.unavailable", "store unavailable")
)
