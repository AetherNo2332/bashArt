package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels of the assets capability. Callers match with
// errors.Is; the transport maps them to a stable status and code through
// foundation/errclass, and no caller ever parses an error string. Every
// sentinel is built by errclass so errclass.Code and errclass.ClassOf classify
// a wrapped error instead of returning "".
var (
	// ErrInvalidInput rejects a malformed request (bad size, bad chunk index,
	// missing identity, unknown ingest mode).
	ErrInvalidInput = errclass.NewError(errclass.ClassInvalid, "assets.invalid_input", "invalid input")
	// ErrQuotaExceeded means the write would exceed the storage grant.
	ErrQuotaExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "assets.quota_exceeded", "storage quota exceeded")
	// ErrDailyBudgetExceeded means the per-day upload budget is exhausted.
	ErrDailyBudgetExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "assets.daily_budget_exceeded", "daily upload budget exceeded")
	// ErrOverLimit means the account is over its grant and the seven-day grace
	// window has already expired: writes are refused until storage is freed.
	ErrOverLimit = errclass.NewError(errclass.ClassQuotaExceeded, "assets.over_limit", "storage over limit")
	// ErrReferenced classifies a resource that is still referenced. DeleteResources
	// no longer fails with it: it excludes the referenced resources (reported in
	// DeleteResult.Referenced) and deletes the rest of the batch. The sentinel
	// stays for callers that classify a shared resource.
	ErrReferenced = errclass.NewError(errclass.ClassConflict, "assets.referenced", "resource is referenced")
	// ErrNotFound covers a missing resource, asset, version or live session.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "assets.not_found", "not found")
	// ErrStoreUnavailable wraps every persistence failure.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "assets.unavailable", "store unavailable")
	// ErrTooManySessions rejects a new chunk session past the per-user cap.
	ErrTooManySessions = errclass.NewError(errclass.ClassRateLimited, "assets.too_many_sessions", "too many active chunk sessions")
	// ErrDeletionPending classifies a trash/restore conflict: the resource is
	// still owned by a failed deletion outbox job and cannot be restored until
	// the retry completes (or is purged).
	ErrDeletionPending = errclass.NewError(errclass.ClassConflict, "assets.deletion_pending", "resource has a pending deletion retry")
	// ErrStorageConnectionFailed classifies a failed storage connection
	// self-check over the active object-storage port.
	ErrStorageConnectionFailed = errclass.NewError(errclass.ClassUnavailable, "assets.storage_unavailable", "storage connection test failed")
)
