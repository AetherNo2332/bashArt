package api

import "errors"

// Classified project failures. They are deliberately distinct: an archived
// project is not "missing", a stale authorization is not a generic conflict,
// and an unknown occupancy answer is not "clear".
var (
	ErrInvalid          = errors.New("project: invalid request")
	ErrDenied           = errors.New("project: denied")
	ErrNotFound         = errors.New("project: not found")
	ErrConflict         = errors.New("project: conflict")
	ErrArchived         = errors.New("project: archived")
	ErrRevisionConflict = errors.New("project: revision conflict")
	ErrWriteBusy        = errors.New("project: active project writes are in progress")
	ErrWriteExpired     = errors.New("project: write claim has expired")
	ErrInUse            = errors.New("project: project still has held work or associations")
	ErrUndecidable      = errors.New("project: occupancy cannot be determined")
	ErrUnavailable      = errors.New("project: dependency unavailable")
)
