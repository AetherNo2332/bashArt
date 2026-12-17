package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Callers match with errors.Is; the HTTP layer maps
// them with errclass. Every sentinel is built by errclass so errclass.Code and
// errclass.ClassOf classify a wrapped error instead of returning "".
var (
	ErrInvalidEntry     = errclass.NewError(errclass.ClassInvalid, "audit.invalid_entry", "invalid entry")
	ErrLimitOutOfRange  = errclass.NewError(errclass.ClassInvalid, "audit.limit_out_of_range", "limit out of range")
	ErrAppendOnlyLedger = errclass.NewError(errclass.ClassConflict, "audit.append_only", "ledger is append-only")
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "audit.unavailable", "store unavailable")
)
