package api

import "errors"

// Classified agent failures. Callers branch with errors.Is; nobody parses
// messages or driver errors to decide what happened.
var (
	ErrInvalid             = errors.New("agent: invalid request")
	ErrDenied              = errors.New("agent: denied")
	ErrNotFound            = errors.New("agent: not found")
	ErrConflict            = errors.New("agent: conflict")
	ErrQueuePaused         = errors.New("agent: queue paused")
	ErrScopeNotEnabled     = errors.New("agent: scope not enabled")
	ErrDefinitionNotFound  = errors.New("agent: definition not found")
	ErrDefinitionMismatch  = errors.New("agent: definition mismatch")
	ErrLeaseLost           = errors.New("agent: lease lost")
	ErrStaleRevision       = errors.New("agent: stale revision")
	ErrIdempotencyReuse    = errors.New("agent: idempotency key reused with a different body")
	ErrApprovalPending     = errors.New("agent: approval pending")
	ErrApprovalExpired     = errors.New("agent: approval expired")
	ErrRunTerminal         = errors.New("agent: run already terminal")
	ErrBudgetExhausted     = errors.New("agent: budget exhausted")
	ErrRecoveryUnavailable = errors.New("agent: continuation recovery ledger unavailable")
)
