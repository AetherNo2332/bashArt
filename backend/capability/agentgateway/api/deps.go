package api

import (
	"context"
	"time"

	"bashart/backend/foundation/identity"
)

// OwnerIdentity is the narrow live Identity active-account port used by
// owner/check. *identity.Module satisfies it; only TaskPrincipal is needed.
//
// TaskPrincipal mints a principal for an active account and returns
// identityapi.ErrUnauthenticated for a missing account and
// identityapi.ErrDenied for an inactive one. The HTTP surface maps those to
// the frozen platform errors not_found and owner_inactive respectively.
type OwnerIdentity interface {
	TaskPrincipal(ctx context.Context, userID string) (identity.Principal, error)
}

// Deps is the complete dependency statement of the agent gateway capability:
// the static configuration, the clock and the one live account port. There is
// no option bag and no post-construction injection.
type Deps struct {
	// Config is the static configuration of the gateway.
	Config Config
	// Now is the clock; optional, defaults to time.Now.
	Now func() time.Time
	// OwnerIdentity is the live Identity active-account check for owner/check.
	OwnerIdentity OwnerIdentity
}
