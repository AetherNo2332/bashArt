package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is and never parse
// error text; the HTTP surface maps them through foundation/errclass.
var (
	// ErrInvalidRequest rejects a caller payload that fails validation.
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "skills.invalid", "invalid skills request")
	// ErrUnauthenticated rejects a request with no live authenticated principal.
	ErrUnauthenticated = errclass.NewError(errclass.ClassUnauthenticated, "skills.unauthenticated", "authentication is required")
	// ErrForbidden rejects an action the caller is not authorized to perform.
	ErrForbidden = errclass.NewError(errclass.ClassDenied, "skills.forbidden", "permission denied")
	// ErrNotFound rejects a reference to a missing skill, version or category.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "skills.not_found", "skill does not exist")
	// ErrConflict rejects a duplicate slug, category or package path.
	ErrConflict = errclass.NewError(errclass.ClassConflict, "skills.conflict", "skill conflict")
	// ErrRevisionConflict rejects a stale optimistic CAS write (revision or base_version_id).
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "skills.revision_conflict", "revision conflict")
	// ErrUnsupported rejects remote install sources when no RemoteFetcher is wired.
	ErrUnsupported = errclass.NewError(errclass.ClassInvalid, "skills.unsupported", "install source is not supported")
	// ErrStoreUnavailable wraps persistence failures from the injected Store port.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "skills.unavailable", "skills store unavailable")
)
