package api

import "errors"

// Classified error sentinels. Callers match with errors.Is; the HTTP layer maps
// them with errclass.
var (
	ErrInvalidEntry     = errors.New("audit: invalid entry")
	ErrLimitOutOfRange  = errors.New("audit: limit out of range")
	ErrAppendOnlyLedger = errors.New("audit: ledger is append-only")
	ErrStoreUnavailable = errors.New("audit: store unavailable")
)
