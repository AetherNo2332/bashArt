package api

import (
	"fmt"

	"bashart/backend/foundation/errclass"
)

// Classified drama errors. Callers match them with errors.Is; LimitError
// carries the field and 1-based location that exceeded a boundary. Every
// sentinel is built through errclass so surface/http reads a stable class and
// code from a wrapped error instead of keeping a second classification switch.
var (
	ErrInvalid              = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "invalid request")
	ErrDenied               = errclass.NewError(errclass.ClassDenied, "drama.denied", "denied")
	ErrNotFound             = errclass.NewError(errclass.ClassNotFound, "drama.not_found", "not found")
	ErrConflict             = errclass.NewError(errclass.ClassConflict, "drama.conflict", "conflict")
	ErrCrossWork            = errclass.NewError(errclass.ClassConflict, "drama.conflict", "episode does not belong to this work")
	ErrShotInFlight         = errclass.NewError(errclass.ClassConflict, "drama.conflict", "the shot has an in-flight job and cannot be overwritten")
	ErrLimitExceeded        = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "limit exceeded")
	ErrConfirmationRequired = errclass.NewError(errclass.ClassConflict, "drama.conflict", "confirmation is required before dispatch")
	ErrConfirmationStale    = errclass.NewError(errclass.ClassConflict, "drama.conflict", "confirmation does not match the current versions")
	ErrPromptTooShort       = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "prompt is shorter than the minimum after the reference header")
	ErrPromptTooLong        = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "prompt is still too long after the maximum condense attempts")
	ErrCondenseRequired     = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "prompt exceeds the maximum and must be condensed")
	ErrInvalidTransition    = errclass.NewError(errclass.ClassInvalid, "drama.invalid", "invalid state transition")
	ErrInsufficientBalance  = errclass.NewError(errclass.ClassQuotaExceeded, "drama.insufficient_balance", "insufficient balance")
	// ErrDeferred stays transport-special: errclass has no 202 class, so the
	// surface overrides the status while still sourcing the code from errclass.
	ErrDeferred             = errclass.NewError(errclass.ClassInternal, "drama.deferred", "result deferred until billing settles and tail frame is ready")
	ErrUnavailable          = errclass.NewError(errclass.ClassUnavailable, "drama.unavailable", "dependency unavailable")
	ErrDuplicateReceipt     = errclass.NewError(errclass.ClassInternal, "drama.internal", "a receipt for this input was already recorded")
	ErrFeatureDisabled      = errclass.NewError(errclass.ClassDenied, "drama.feature_disabled", "short drama feature is disabled")
	ErrEpisodesLocked       = errclass.NewError(errclass.ClassConflict, "drama.conflict", "episodes already exist and the catalog cannot be replaced")
	ErrImportConflict       = errclass.NewError(errclass.ClassConflict, "drama.conflict", "import would overwrite a work owned by another user")
)

// LimitError locates an exceeded boundary: Field is the rule name, Index is the
// 1-based chapter/episode/shot position (0 when the limit is work-wide), Limit
// is the allowed value and Actual the observed value.
type LimitError struct {
	Field  string
	Index  int
	Limit  int
	Actual int
}

func (e *LimitError) Error() string {
	if e.Index > 0 {
		return fmt.Sprintf("drama: %s at position %d: %d exceeds limit %d", e.Field, e.Index, e.Actual, e.Limit)
	}
	return fmt.Sprintf("drama: %s: %d exceeds limit %d", e.Field, e.Actual, e.Limit)
}

// Unwrap makes errors.Is(err, ErrLimitExceeded) true for every boundary.
func (e *LimitError) Unwrap() error { return ErrLimitExceeded }
