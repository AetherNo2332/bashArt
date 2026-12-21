package api

import "bashart/backend/foundation/errclass"

// Classified workbench errors. They are deliberately distinct: a batch
// conflict is not a generic conflict, and a disabled preset is not "missing".
// Every sentinel is built through errclass so surface/http reads a stable
// class and code from a wrapped error instead of keeping a second switch.
var (
	ErrInvalid             = errclass.NewError(errclass.ClassInvalid, "workbench.invalid", "invalid request")
	ErrDenied              = errclass.NewError(errclass.ClassDenied, "workbench.denied", "denied")
	ErrNotFound            = errclass.NewError(errclass.ClassNotFound, "workbench.not_found", "not found")
	ErrConflict            = errclass.NewError(errclass.ClassConflict, "workbench.conflict", "conflict")
	ErrBatchConflict       = errclass.NewError(errclass.ClassConflict, "workbench.batch_conflict", "batch index already has different content")
	ErrFingerprintMismatch = errclass.NewError(errclass.ClassConflict, "workbench.fingerprint_mismatch", "idempotency fingerprint mismatch")
	ErrDisabled            = errclass.NewError(errclass.ClassConflict, "workbench.disabled", "catalog entry is disabled")
	ErrUnavailable         = errclass.NewError(errclass.ClassUnavailable, "workbench.unavailable", "dependency unavailable")
	ErrChargeLimitExceeded = errclass.NewError(errclass.ClassConflict, "workbench.charge_limit_exceeded", "authorized charge limit exceeded")
)
