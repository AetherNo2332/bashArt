package modelaccess

import (
	"errors"
	"strings"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

var (
	// ErrAccountRequired means no account facts were supplied.
	ErrAccountRequired = errors.New("modelaccess: account is required")
	// ErrUnsupportedRole means the account role cannot be minted into a principal.
	ErrUnsupportedRole = errors.New("modelaccess: account role is not user or admin")
)

// DefaultCapabilities is the capability set a regular account may request. It
// is only a request; authz.Factory trims it to the role ceiling.
func DefaultCapabilities() identity.CapabilitySet {
	return identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite)
}

// AccountFacts maps a persisted account onto authz facts. Role must be user or
// admin; status is passed through unchanged so a disabled account is denied by
// authz rather than silently promoted.
func AccountFacts(user *model.User, capabilities identity.CapabilitySet) (authz.UserFacts, error) {
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return authz.UserFacts{}, ErrAccountRequired
	}
	var role authz.AccountRole
	switch user.Role {
	case model.UserRoleUser:
		role = authz.AccountRoleUser
	case model.UserRoleAdmin:
		role = authz.AccountRoleAdmin
	default:
		return authz.UserFacts{}, ErrUnsupportedRole
	}
	if len(capabilities) == 0 {
		capabilities = DefaultCapabilities()
	}
	return authz.UserFacts{
		ID:           user.ID,
		Role:         role,
		Status:       authz.AccountStatus(user.Status),
		Capabilities: capabilities,
	}, nil
}

// IsAdmin reports whether the account holds the admin role. Visibility bypass
// is derived from this, never from a request field.
func IsAdmin(user *model.User) bool {
	return user != nil && user.Role == model.UserRoleAdmin
}
