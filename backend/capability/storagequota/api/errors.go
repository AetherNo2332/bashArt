package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels of the storagequota capability. Callers match
// with errors.Is; the transport maps them to a stable status through
// foundation/errclass, and no caller parses an error string. Every sentinel
// is built by errclass so errclass.Code and errclass.ClassOf classify a wrapped
// error instead of returning "".
var (
	// ErrInvalidInput rejects a malformed request (bad size, missing identity,
	// unknown grant source, out-of-range validity window).
	ErrInvalidInput = errclass.NewError(errclass.ClassInvalid, "storagequota.invalid_input", "invalid input")
	// ErrQuotaExceeded means the write would exceed the effective storage grant.
	ErrQuotaExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "storagequota.quota_exceeded", "storage quota exceeded")
	// ErrDailyBudgetExceeded means the per-day upload budget is exhausted.
	ErrDailyBudgetExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "storagequota.daily_budget_exceeded", "daily upload budget exceeded")
	// ErrOverLimit means the account is over its grant and the seven-day grace
	// window has already expired: writes are refused until storage is freed.
	ErrOverLimit = errclass.NewError(errclass.ClassQuotaExceeded, "storagequota.over_limit", "storage over limit")
	// ErrNotFound covers a missing grant ledger row.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "storagequota.not_found", "not found")
	// ErrStoreUnavailable wraps every persistence failure.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "storagequota.unavailable", "store unavailable")
	// ErrGrantReferenceKeyTaken classifies a ledger issuance whose non-empty
	// reference_key already exists: the duplicate issuance is refused rather
	// than written a second time.
	ErrGrantReferenceKeyTaken = errclass.NewError(errclass.ClassConflict, "storagequota.grant_reference_key_taken", "grant reference key already issued")
	// ErrRevisionConflict classifies a policy write whose expected revision does
	// not match the current row: a stale concurrent edit, not a value error.
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "storagequota.revision_conflict", "policy revision conflict")
	// ErrInvalidPolicy rejects a capacity policy document that fails range,
	// identifier or uniqueness validation before it is persisted.
	ErrInvalidPolicy = errclass.NewError(errclass.ClassInvalid, "storagequota.invalid_policy", "invalid quota policy")
)
