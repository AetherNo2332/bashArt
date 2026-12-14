package internal

import (
	"fmt"

	"bashart/backend/capability/identity/api"
)

// ActiveAccount rejects any account row that is not active. It is checked when a
// principal is minted and again by scopeauthz, so a suspended account cannot
// carry authority even if a session row survived.
func ActiveAccount(user api.User) error {
	if user.ID == "" {
		return fmt.Errorf("%w: account has no id", api.ErrUnauthenticated)
	}
	if user.Status != "active" {
		return fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	return nil
}

// Capabilities is the role → capability ceiling table. The default branch is the
// fail-closed one: an unknown role gets read only.
func Capabilities(role string) []api.Capability {
	switch role {
	case "admin":
		return []api.Capability{"read", "write", "manage", "admin"}
	case "user", "":
		return []api.Capability{"read", "write"}
	default:
		return []api.Capability{"read"}
	}
}

// WorkerCapabilities is the ceiling of a worker actor: it can read and write the
// run's data, never manage or administer it.
func WorkerCapabilities() []api.Capability {
	return []api.Capability{"read", "write"}
}

// SystemCapabilities is the ceiling of an internal job principal.
func SystemCapabilities() []api.Capability {
	return []api.Capability{"read"}
}
