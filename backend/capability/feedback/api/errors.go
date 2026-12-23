// axis: none

package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is and never parse an
// error string; the HTTP surface maps them with foundation/errclass.
var (
	// ErrInvalidRequest rejects a caller-supplied payload that fails the
	// capability's own validation (empty title, unknown kind/status, a note or
	// attachment list outside its bounds).
	ErrInvalidRequest = errclass.NewError(errclass.ClassInvalid, "feedback.invalid", "invalid request")
	// ErrNotFound rejects a reference to a feedback row that does not exist.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "feedback.not_found", "feedback does not exist")
	// ErrForbidden rejects a caller that is not allowed to act on the row. It is
	// never used to hide a missing row: the surface still answers 404 for an
	// absent row.
	ErrForbidden = errclass.NewError(errclass.ClassDenied, "feedback.forbidden", "feedback action is not permitted")
	// ErrStoreUnavailable wraps every persistence failure of the injected ports.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "feedback.unavailable", "store unavailable")
)
