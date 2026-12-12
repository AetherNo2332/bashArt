package durablejob

import "errors"

var (
	ErrNoJob              = errors.New("durablejob: no job available")
	ErrNotClaimable       = errors.New("durablejob: job is not claimable")
	ErrStaleClaim         = errors.New("durablejob: claim is stale")
	ErrLeaseExpired       = errors.New("durablejob: lease expired")
	ErrTerminalConflict   = errors.New("durablejob: terminal state conflict")
	ErrConditionNotMet    = errors.New("durablejob: condition not met")
	ErrUnsupportedOutcome = errors.New("durablejob: unsupported outcome")
	ErrInvalidTable       = errors.New("durablejob: invalid table")
	ErrInvalidConfig      = errors.New("durablejob: invalid config")
	ErrUnsupportedDialect = errors.New("durablejob: unsupported dialect")
)
