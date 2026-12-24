package api

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound              = errors.New("logicalmodel: record not found")
	ErrConflict              = errors.New("logicalmodel: conflicting record")
	ErrInvalid               = errors.New("logicalmodel: invalid input")
	ErrGroupNotFound         = errors.New("logicalmodel: user group not found")
	ErrDefaultGroupProtected = errors.New("logicalmodel: the default user group cannot be deleted")
	// ErrGroupInUse: 分组被账号占用，不可删除。 It wraps ErrConflict so the
	// conflict classification (HTTP 409) applies to the occupied-group refusal.
	ErrGroupInUse = fmt.Errorf("%w: group is in use by accounts", ErrConflict)
	// ErrGroupUserCounterUnavailable is returned when the identity account-count
	// port needed to protect a group deletion has not been injected. Callers
	// fail closed instead of deleting without the occupancy check.
	ErrGroupUserCounterUnavailable = errors.New("logicalmodel: group user counter port is not configured")
	ErrGroupRatioOutOfRange        = errors.New("logicalmodel: group multiplier is outside [1, 1<<40]")
	ErrCurrencyUnsupported         = errors.New("logicalmodel: unsupported price currency")
	ErrRouteDispatchUncertain      = errors.New("logicalmodel: route dispatch outcome is uncertain; refusing to resend")
	ErrNoRoute                     = errors.New("logicalmodel: no permitted route is available")
	ErrRevisionImmutable           = errors.New("logicalmodel: published revision is immutable")
	ErrCapabilityMismatch          = errors.New("logicalmodel: revision capability spec is not covered by channel capability")
	ErrInvalidState                = errors.New("logicalmodel: illegal dispatch state transition")
	// ErrChannelDirectoryUnavailable is returned when the channel read surface
	// needed for route diagnostics has not been injected. Callers fail closed.
	ErrChannelDirectoryUnavailable = errors.New("logicalmodel: channel read surface is not configured")

	// ErrDefaultNotFound is returned by a point lookup (Get) with no row.
	ErrDefaultNotFound = errors.New("logicalmodel: model default not found")
	// ErrDefaultModelInvalid is returned when a stored or submitted model id
	// is absent, archived, disabled or of the wrong capability. Resolve and
	// Set fail closed on it rather than falling back.
	ErrDefaultModelInvalid = errors.New("logicalmodel: default model is invalid for capability")
	// ErrDefaultRevisionConflict is the CAS failure of Defaults.Set.
	ErrDefaultRevisionConflict = errors.New("logicalmodel: model default revision conflict")
)
