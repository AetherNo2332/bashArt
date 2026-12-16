package api

import (
	"errors"
	"fmt"
)

// Classified drama errors. Callers match them with errors.Is; LimitError
// carries the field and 1-based location that exceeded a boundary.
var (
	ErrInvalid              = errors.New("drama: invalid request")
	ErrDenied               = errors.New("drama: denied")
	ErrNotFound             = errors.New("drama: not found")
	ErrConflict             = errors.New("drama: conflict")
	ErrCrossWork            = errors.New("drama: episode does not belong to this work")
	ErrShotInFlight         = errors.New("drama: the shot has an in-flight job and cannot be overwritten")
	ErrLimitExceeded        = errors.New("drama: limit exceeded")
	ErrConfirmationRequired = errors.New("drama: confirmation is required before dispatch")
	ErrConfirmationStale    = errors.New("drama: confirmation does not match the current versions")
	ErrPromptTooShort       = errors.New("drama: prompt is shorter than the minimum after the reference header")
	ErrPromptTooLong        = errors.New("drama: prompt is still too long after the maximum condense attempts")
	ErrCondenseRequired     = errors.New("drama: prompt exceeds the maximum and must be condensed")
	ErrInvalidTransition    = errors.New("drama: invalid state transition")
	ErrInsufficientBalance  = errors.New("drama: insufficient balance")
	ErrDeferred             = errors.New("drama: result deferred until billing settles and tail frame is ready")
	ErrUnavailable          = errors.New("drama: dependency unavailable")
	ErrDuplicateReceipt     = errors.New("drama: a receipt for this input was already recorded")
	ErrFeatureDisabled      = errors.New("drama: short drama feature is disabled")
	ErrEpisodesLocked       = errors.New("drama: episodes already exist and the catalog cannot be replaced")
	ErrImportConflict       = errors.New("drama: import would overwrite a work owned by another user")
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
