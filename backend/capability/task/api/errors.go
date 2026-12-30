package api

import (
	"errors"
	"fmt"

	billingapi "bashart/backend/capability/billing/api"
)

// Classified task control-plane failures. Callers branch with errors.Is; no
// caller parses driver or provider text to decide what happened.
var (
	ErrInvalid                     = errors.New("task: invalid request")
	ErrDenied                      = errors.New("task: denied")
	ErrNotFound                    = errors.New("task: not found")
	ErrConflict                    = errors.New("task: conflict")
	ErrFingerprintMismatch         = errors.New("task: idempotency fingerprint mismatch")
	ErrChargeLimitExceeded         = errors.New("task: authorized charge limit exceeded")
	ErrActiveTaskLimitExceeded     = errors.New("task: active task limit exceeded")
	ErrRetryCapUnavailable         = errors.New("task: retry cap unavailable")
	ErrMediaRecoveryRefunded       = errors.New("task: refunded task recovery requires an explicit billing decision and an idempotent recovery request")
	ErrRecoveryInvalidRequest      = errors.New("task: recovery request is invalid")
	ErrRecoveryStateConflict       = errors.New("task: task state does not allow recovery")
	ErrRecoveryIdempotencyConflict = errors.New("task: recovery idempotency key was used with a different request")
	ErrRecoveryUnavailable         = errors.New("task: recovery dependency is unavailable")
	ErrLeaseInvalid                = errors.New("task: control binding or lease is invalid")
	ErrLeaseLost                   = errors.New("task: execution lease was lost")
	ErrNoTask                      = errors.New("task: no claimable task")
	ErrBillingUnavailable          = errors.New("task: billing evidence unavailable")
	// ErrInsufficientCredits wraps the billing insufficient-credit sentinel.
	// The task capability owns no second same-shaped balance error; errors.Is
	// still reaches the billing owner through the wrap chain. This is the
	// account-balance refusal, distinct from ErrChargeLimitExceeded (the
	// per-task authorized charge ceiling).
	ErrInsufficientCredits = fmt.Errorf("%w: task cannot cover the reserve", billingapi.ErrInsufficientCredits)
	ErrInvalidPolicy               = errors.New("task: invalid policy")
	ErrRevisionConflict            = errors.New("task: policy revision conflict")
	ErrPolicyStoreUnavailable      = errors.New("task: policy store unavailable")
	ErrOverviewUnavailable         = errors.New("task: overview read axis is unavailable")
)
