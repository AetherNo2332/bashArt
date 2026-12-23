package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is and never parse an
// error string; the HTTP surface maps them with foundation/errclass.
var (
	// ErrInvalidRequest rejects a caller-supplied payload that fails the
	// capability's own validation (empty title, unknown level/type, bad link).
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "announcements.invalid", "invalid request")
	// ErrNotFound rejects a reference to an announcement or banner that does not
	// exist.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "announcements.not_found", "announcement does not exist")
	// ErrRevisionConflict rejects a write whose expected revision no longer
	// matches the stored row. The contender never overwrites the winner.
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "announcements.conflict", "announcement revision conflict")
	// ErrStoreUnavailable wraps every persistence failure of the injected ports.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "announcements.unavailable", "store unavailable")
)
