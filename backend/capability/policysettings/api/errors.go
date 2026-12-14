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
	// ErrVersionUnavailable wraps a failed broadcast after a stored write.
	ErrVersionUnavailable = errors.New("policysettings: version broadcast unavailable")
)
