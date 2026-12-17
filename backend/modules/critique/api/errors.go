package api

import "errors"

// Classified critique failures. Reads and writes fail closed on owner/scope.
var (
	ErrInvalid       = errors.New("critique: invalid request")
	ErrDenied        = errors.New("critique: denied")
	ErrNotFound      = errors.New("critique: not found")
	ErrConflict      = errors.New("critique: conflict")
	ErrSourceMissing = errors.New("critique: review source missing")
	ErrStale         = errors.New("critique: report stale")
	ErrRubricMissing = errors.New("critique: rubric version missing")
	ErrInvalidOutput = errors.New("critique: invalid model output")
	ErrUnavailable   = errors.New("critique: dependency unavailable")
)
