package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is and never parse an
// error string; the HTTP surface maps them with foundation/errclass.
var (
	// ErrInvalid rejects a payload or query parameter that fails validation.
	ErrInvalid = errclass.NewError(errclass.ClassInvalid, "feedback.invalid", "invalid feedback request")
	// ErrNotFound rejects a reference to a feedback row that does not exist.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "feedback.not_found", "feedback does not exist")
	// ErrConflict rejects a stale optimistic revision or disallowed state transition.
	ErrConflict = errclass.NewError(errclass.ClassConflict, "feedback.conflict", "feedback conflict")
	// ErrUnauthenticated rejects a caller without a resolved authenticated identity.
	ErrUnauthenticated = errclass.NewError(errclass.ClassUnauthenticated, "feedback.unauthenticated", "authentication is required")
	// ErrForbidden rejects a caller without administrator authorization.
	ErrForbidden = errclass.NewError(errclass.ClassDenied, "feedback.forbidden", "administrator authorization is required")
	// ErrUnavailable wraps failures from injected persistence or authorization ports.
	ErrUnavailable = errclass.NewError(errclass.ClassUnavailable, "feedback.unavailable", "feedback service unavailable")
)
