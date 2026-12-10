package bootstrap

import (
	"context"
	"time"

	"yingce/backend/internal/identity"
	taskmod "yingce/backend/internal/task"
)

// testTaskControlGrantor mints a grant for the server-side principal without a
// target ownership lookup. Fixtures that exercise submission plumbing (not
// authorization) use it; control-plane authorization tests build the real
// ControlService with the consumer's adapter authorizer instead.
type testTaskControlGrantor struct{}

func (testTaskControlGrantor) GrantForTarget(_ context.Context, principal identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if !principal.Owner.Valid() || !target.Valid() {
		return identity.Grant{}, taskmod.ErrTargetUnauthorized
	}
	return identity.Grant{
		ID:           "grant-" + string(target.Kind) + "-" + target.ID,
		Subject:      principal.Subject(),
		Owner:        principal.Owner,
		Target:       target,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    time.Now().Add(time.Hour),
	}, nil
}

var _ taskControlGrantor = testTaskControlGrantor{}
