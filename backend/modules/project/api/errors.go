package api

import "bashart/backend/foundation/errclass"

// Classified project failures. They are deliberately distinct: an archived
// project is not "missing", a stale authorization is not a generic conflict,
// and an unknown occupancy answer is not "clear". Every sentinel is built
// through errclass so surface/http reads a stable class and code from a
// wrapped error instead of keeping a second classification switch.
var (
	ErrInvalid          = errclass.NewError(errclass.ClassInvalid, "project.invalid", "invalid request")
	ErrDenied           = errclass.NewError(errclass.ClassDenied, "project.denied", "denied")
	ErrNotFound         = errclass.NewError(errclass.ClassNotFound, "project.not_found", "not found")
	ErrConflict         = errclass.NewError(errclass.ClassConflict, "project.conflict", "conflict")
	ErrArchived         = errclass.NewError(errclass.ClassConflict, "project.archived", "archived")
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "project.revision_conflict", "revision conflict")
	ErrWriteBusy        = errclass.NewError(errclass.ClassConflict, "project.write_busy", "active project writes are in progress")
	ErrWriteExpired     = errclass.NewError(errclass.ClassConflict, "project.write_expired", "write claim has expired")
	ErrInUse            = errclass.NewError(errclass.ClassConflict, "project.in_use", "project still has held work or associations")
	ErrUndecidable      = errclass.NewError(errclass.ClassConflict, "project.occupancy_undecidable", "occupancy cannot be determined")
	ErrUnavailable      = errclass.NewError(errclass.ClassUnavailable, "project.unavailable", "dependency unavailable")
)
