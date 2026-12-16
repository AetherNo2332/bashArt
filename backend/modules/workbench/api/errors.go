package api

import "errors"

// Classified workbench errors. They are deliberately distinct: a batch
// conflict is not a generic conflict, and a disabled preset is not "missing".
var (
	ErrInvalid             = errors.New("workbench: invalid request")
	ErrDenied              = errors.New("workbench: denied")
	ErrNotFound            = errors.New("workbench: not found")
	ErrConflict            = errors.New("workbench: conflict")
	ErrBatchConflict       = errors.New("workbench: batch index already has different content")
	ErrFingerprintMismatch = errors.New("workbench: idempotency fingerprint mismatch")
	ErrDisabled            = errors.New("workbench: catalog entry is disabled")
	ErrUnavailable         = errors.New("workbench: dependency unavailable")
	ErrChargeLimitExceeded = errors.New("workbench: authorized charge limit exceeded")
)
