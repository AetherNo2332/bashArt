package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is and never parse an
// error string; the HTTP surface maps them with foundation/errclass. Every
// sentinel is built by errclass so errclass.Code, errclass.ClassOf and the
// stable HTTP status keep working through a wrapped error instead of returning
// "" / ClassInternal.
var (
	// ErrInvalidKey rejects a key that is empty, too long or not identifier-shaped.
	ErrInvalidKey = errclass.NewError(errclass.ClassInvalid, "policysettings.key", "invalid key")
	// ErrUnknownKey rejects a write to a switch this capability does not own: a
	// typo must not create a row nothing ever reads.
	ErrUnknownKey = errclass.NewError(errclass.ClassInvalid, "policysettings.unknown_key", "unknown setting key")
	// ErrMissingKey is the fail-closed read result: no row, no zero value.
	ErrMissingKey = errclass.NewError(errclass.ClassNotFound, "policysettings.missing", "missing setting")
	// ErrInvalidValue is the fail-closed parse result: the row is not the JSON
	// shape the typed reader asked for (including JSON null).
	ErrInvalidValue = errclass.NewError(errclass.ClassInvalid, "policysettings.value", "invalid setting value")
	// ErrInvalidActor rejects a write with no attributable principal.
	ErrInvalidActor = errclass.NewError(errclass.ClassInvalid, "policysettings.actor", "invalid actor")
	// ErrStoreUnavailable wraps every persistence failure of the Values port.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "policysettings.unavailable", "store unavailable")
	// ErrRevisionConflict rejects a write whose expected revision no longer
	// matches the row (or a create when the row already exists). The caller
	// re-reads the current setting and retries with its revision.
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "policysettings.conflict", "setting revision conflict")
)
