package assembly

import (
	"context"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings"
)

// policySource adapts the policysettings module to the narrow registration
// policy port identity consumes. policysettings/api.RegistrationPolicy is an
// alias of identityapi.RegistrationPolicy, so the projection returns the
// policy facts directly at the composition root without a field-by-field
// mapping.
type policySource struct {
	policy *policysettings.Module
}

// RegistrationPolicy reads the registration/login facts fail-closed.
func (p policySource) RegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	return p.policy.RegistrationPolicy(ctx)
}
