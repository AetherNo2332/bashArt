package authz

import "errors"

// Stable sentinel errors for scope resolution. Callers branch with errors.Is,
// never with error text.
var (
	ErrInvalidScope              = errors.New("authz: invalid scope reference")
	ErrScopeUnregistered         = errors.New("authz: scope kind is not registered")
	ErrScopeAlreadyRegistered    = errors.New("authz: scope kind is already registered")
	ErrInvalidScopeResolver      = errors.New("authz: invalid scope resolver")
	ErrScopeRegistryUnavailable  = errors.New("authz: scope registry unavailable")
	ErrScopeResolverFailed       = errors.New("authz: scope resolver failed")
	ErrScopeContextRequired      = errors.New("authz: scope resolution context is required")
	ErrInvalidResolvedScope      = errors.New("authz: invalid resolved scope")
	ErrScopeCapabilityEscalation = errors.New("authz: resolved scope exceeds the principal capability snapshot")
	ErrScopeExpired              = errors.New("authz: resolved scope expired")
	ErrScopeClockRequired        = errors.New("authz: scope validation time is required")
	ErrScopeOutlivesGrant        = errors.New("authz: resolved scope outlives its grant")
	ErrInvalidScopeLimit         = errors.New("authz: invalid resolved owner limit")
	ErrEmptyResolvedScope        = errors.New("authz: resolved scope set is empty")
	ErrScopeLimitExceeded        = errors.New("authz: resolved owner count exceeds the limit")
	ErrDuplicateResolvedOwner    = errors.New("authz: resolved scope set contains a duplicate owner")
)
