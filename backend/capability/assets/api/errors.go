package api

import "errors"

// Classified error sentinels of the assets capability. Callers match with
// errors.Is and the transport maps them to a stable status; no caller ever
// parses an error string.
var (
	// ErrInvalidInput rejects a malformed request (bad size, bad chunk index,
	// missing identity, unknown ingest mode).
	ErrInvalidInput = errors.New("assets: invalid input")
	// ErrQuotaExceeded means the write would exceed the storage grant.
	ErrQuotaExceeded = errors.New("assets: storage quota exceeded")
	// ErrDailyBudgetExceeded means the per-day upload budget is exhausted.
	ErrDailyBudgetExceeded = errors.New("assets: daily upload budget exceeded")
	// ErrOverLimit means the account is over its grant and the seven-day grace
	// window has already expired: writes are refused until storage is freed.
	ErrOverLimit = errors.New("assets: storage over limit")
	// ErrReferenced classifies a resource that is still referenced. DeleteResources
	// no longer fails with it: it excludes the referenced resources (reported in
	// DeleteResult.Referenced) and deletes the rest of the batch. The sentinel
	// stays for callers that classify a shared resource.
	ErrReferenced = errors.New("assets: resource is referenced")
	// ErrNotFound covers a missing resource, asset, version or live session.
	ErrNotFound = errors.New("assets: not found")
	// ErrStoreUnavailable wraps every persistence failure.
	ErrStoreUnavailable = errors.New("assets: store unavailable")
	// ErrTooManySessions rejects a new chunk session past the per-user cap.
	ErrTooManySessions = errors.New("assets: too many active chunk sessions")
)
