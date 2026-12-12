package application

import (
	"context"

	"yingce/backend/internal/identity"
	taskmod "yingce/backend/internal/task"
)

// ControlGrantorFunc adapts the composition root's principal and grant
// capabilities to the task control grantor. Either missing function keeps the
// grantor fail-closed; a caller cannot mint a task control binding from it.
type ControlGrantorFunc struct {
	Principal func(string) (identity.Principal, error)
	Target    func(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}

var _ ControlGrantor = ControlGrantorFunc{}

func (g ControlGrantorFunc) TaskPrincipal(user string) (identity.Principal, error) {
	if g.Principal == nil {
		return identity.Principal{}, ErrUnavailable
	}
	return g.Principal(user)
}

func (g ControlGrantorFunc) GrantForTarget(ctx context.Context, principal identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if g.Target == nil {
		return identity.Grant{}, ErrUnavailable
	}
	return g.Target(ctx, principal, target)
}
