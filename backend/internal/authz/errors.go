package authz

import "errors"

// Stable sentinel errors. Callers branch with errors.Is, never with error text.
var (
	ErrFactoryUnavailable        = errors.New("authz: principal factory unavailable")
	ErrInvalidUserFacts          = errors.New("authz: invalid user facts")
	ErrAccountNotActive          = errors.New("authz: account is not active")
	ErrInvalidAgentFacts         = errors.New("authz: invalid agent facts")
	ErrCapabilityNotAllowed      = errors.New("authz: capability is not allowed")
	ErrInvalidPrincipal          = errors.New("authz: invalid principal")
	ErrInvalidOwner              = errors.New("authz: invalid owner scope")
	ErrInvalidCapability         = errors.New("authz: invalid capability")
	ErrInvalidTarget             = errors.New("authz: invalid resource target")
	ErrInvalidAuthorizer         = errors.New("authz: invalid target authorizer")
	ErrRegistryUnavailable       = errors.New("authz: target registry unavailable")
	ErrTargetUnregistered        = errors.New("authz: target kind is not registered")
	ErrTargetAlreadyRegistered   = errors.New("authz: target kind is already registered")
	ErrInvalidGrant              = errors.New("authz: invalid grant")
	ErrGrantExpired              = errors.New("authz: grant expired")
	ErrGrantEpochMismatch        = errors.New("authz: grant epoch mismatch")
	ErrInvalidGrantEpoch         = errors.New("authz: invalid expected grant epoch")
	ErrGrantSubjectMismatch      = errors.New("authz: grant subject mismatch")
	ErrGrantOwnerMismatch        = errors.New("authz: grant owner mismatch")
	ErrGrantTargetMismatch       = errors.New("authz: grant target mismatch")
	ErrGrantCapabilityMissing    = errors.New("authz: grant does not contain the requested capability")
	ErrGrantCapabilityEscalation = errors.New("authz: grant exceeds the principal capability snapshot")
)
