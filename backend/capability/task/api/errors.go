package api

import "errors"

// Classified task control-plane failures. Callers branch with errors.Is; no
// caller parses driver or provider text to decide what happened.
var (
	ErrInvalid                 = errors.New("task: invalid request")
	ErrDenied                  = errors.New("task: denied")
	ErrNotFound                = errors.New("task: not found")
	ErrConflict                = errors.New("task: conflict")
	ErrFingerprintMismatch     = errors.New("task: idempotency fingerprint mismatch")
	ErrChargeLimitExceeded     = errors.New("task: authorized charge limit exceeded")
	ErrActiveTaskLimitExceeded = errors.New("task: active task limit exceeded")
	ErrRetryCapUnavailable     = errors.New("task: retry cap unavailable")
	ErrMediaRecoveryRefunded   = errors.New("task: refunded media recovery requires a new authorization")
	ErrLeaseInvalid            = errors.New("task: control binding or lease is invalid")
	ErrLeaseLost               = errors.New("task: execution lease was lost")
	ErrNoTask                  = errors.New("task: no claimable task")
	ErrBillingUnavailable      = errors.New("task: billing evidence unavailable")
	ErrInvalidPolicy           = errors.New("task: invalid policy")
	ErrRevisionConflict        = errors.New("task: policy revision conflict")
	ErrPolicyStoreUnavailable  = errors.New("task: policy store unavailable")
)
