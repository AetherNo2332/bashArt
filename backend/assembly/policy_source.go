package assembly

import (
	"context"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/snapshot"
)

// policySource adapts the generic policysettings KV store to the narrow
// registration policy port identity consumes. The projection reads the six
// identity-owned registration facts through the generic snapshot read face; a
// missing or malformed row fails closed, no zero value is projected.
type policySource struct {
	policy *policysettings.Module
}

// RegistrationPolicy reads the registration/login facts fail-closed.
func (p policySource) RegistrationPolicy(ctx context.Context) (identityapi.RegistrationPolicy, error) {
	rows, err := p.policy.Snapshot(ctx, []string{
		identityapi.KeyRequireEmailOnRegister,
		identityapi.KeyVerificationCodeEnabled,
		identityapi.KeyLoginMode,
		identityapi.KeyAgreementTitle,
		identityapi.KeyAgreementContent,
		identityapi.KeyLinuxDOEnabled,
	})
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	snap, err := snapshot.New(snapshot.Deps{Raw: rows.Values})
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	requireEmail, err := snap.Bool(identityapi.KeyRequireEmailOnRegister)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	requireVerification, err := snap.Bool(identityapi.KeyVerificationCodeEnabled)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	loginMode, err := snap.String(identityapi.KeyLoginMode)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	title, err := snap.String(identityapi.KeyAgreementTitle)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	content, err := snap.String(identityapi.KeyAgreementContent)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	linuxDOEnabled, err := snap.Bool(identityapi.KeyLinuxDOEnabled)
	if err != nil {
		return identityapi.RegistrationPolicy{}, err
	}
	return identityapi.RegistrationPolicy{
		RequireEmail:        requireEmail,
		RequireVerification: requireVerification,
		LoginMode:           loginMode,
		AgreementTitle:      title,
		AgreementContent:    content,
		LinuxDOEnabled:      linuxDOEnabled,
	}, nil
}
