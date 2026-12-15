package api

import "errors"

// Classified error sentinels. Callers match with errors.Is and never parse an
// error string; the HTTP surface maps them with foundation/errclass.
var (
	// ErrInvalidKey rejects a key that is empty, too long or not identifier-shaped.
	ErrInvalidKey = errors.New("policysettings: invalid key")
	// ErrUnknownKey rejects a write to a switch this capability does not own: a
	// typo must not create a row nothing ever reads.
	ErrUnknownKey = errors.New("policysettings: unknown setting key")
	// ErrMissingKey is the fail-closed read result: no row, no zero value.
	ErrMissingKey = errors.New("policysettings: missing setting")
	// ErrInvalidValue is the fail-closed parse result: the row is not the JSON
	// shape the typed reader asked for (including JSON null).
	ErrInvalidValue = errors.New("policysettings: invalid setting value")
	// ErrInvalidActor rejects a write with no attributable principal.
	ErrInvalidActor = errors.New("policysettings: invalid actor")
	// ErrStoreUnavailable wraps every persistence failure of the Values port.
	ErrStoreUnavailable = errors.New("policysettings: store unavailable")
	// ErrRevisionConflict rejects a write whose expected revision no longer
	// matches the row (or a create when the row already exists). The caller
	// re-reads the current setting and retries with its revision.
	ErrRevisionConflict = errors.New("policysettings: setting revision conflict")
)
