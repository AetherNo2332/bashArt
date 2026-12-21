package api

import "errors"

var (
	ErrNotFound               = errors.New("logicalmodel: record not found")
	ErrConflict               = errors.New("logicalmodel: conflicting record")
	ErrInvalid                = errors.New("logicalmodel: invalid input")
	ErrGroupNotFound          = errors.New("logicalmodel: user group not found")
	ErrDefaultGroupProtected  = errors.New("logicalmodel: the default user group cannot be deleted")
	ErrGroupRatioOutOfRange   = errors.New("logicalmodel: group multiplier is outside [1, 1<<40]")
	ErrCurrencyUnsupported    = errors.New("logicalmodel: unsupported price currency")
	ErrRouteDispatchUncertain = errors.New("logicalmodel: route dispatch outcome is uncertain; refusing to resend")
	ErrNoRoute                = errors.New("logicalmodel: no permitted route is available")
	ErrRevisionImmutable      = errors.New("logicalmodel: published revision is immutable")
	ErrCapabilityMismatch     = errors.New("logicalmodel: revision capability spec is not covered by channel capability")
	ErrInvalidState           = errors.New("logicalmodel: illegal dispatch state transition")
)
