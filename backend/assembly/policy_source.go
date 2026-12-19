package assembly

import (
	"context"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings"
)

// policySource adapts the policysettings module to the narrow registration
// policy port identity consumes. The projection maps one capability's DTO onto
// the other's here at the composition root; neither capability imports the other.
type policySource struct {
	policy *policysettings.Module
}

// RegistrationPolicy reads the registration/login facts fail-closed.
func (p policySource) RegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	reg, err := p.policy.RegistrationPolicy(ctx)
	if err != nil {
		return api.RegistrationPolicy{}, err
	}
	return api.RegistrationPolicy{
		RequireEmail:        reg.RequireEmail,
		RequireVerification: reg.RequireVerification,
		LoginMode:           reg.LoginMode,
		AgreementTitle:      reg.AgreementTitle,
		AgreementContent:    reg.AgreementContent,
		LinuxDOEnabled:      reg.LinuxDOEnabled,
	}, nil
}
