package api

import "errors"

// Classified error sentinels. Callers match with errors.Is; the HTTP layer maps
// them with errclass.
var (
	// ErrInvalid classifies a malformed dependency statement or argument.
	ErrInvalid = errors.New("mail: invalid")
	// ErrUnavailable classifies a mail capability that cannot deliver, log,
	// sweep or read its policy right now.
	ErrUnavailable = errors.New("mail: unavailable")
)