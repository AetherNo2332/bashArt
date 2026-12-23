// axis: identity.api.public-auth | root: PublicAuthSettings

package api

// The login configuration snapshot, the OIDC provider views and the bound public
// identity are one invariant: what an unauthenticated caller may know before a
// session exists.

// PublicAuthUser is the public projection of a bound federated identity. When no
// identity is bound both Provider and Subject stay empty — the raw account is
// not presented as a federated identity.
type PublicAuthUser struct {
	UserID   string `json:"user_id"`
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
}

// PublicAuthSettings is the unauthenticated snapshot of the login configuration
// the auth UI needs before a session exists. Every field is a policy fact: the
// only constant is Available, which reports that the public endpoint exists.
// The capability owns every decision; consumers only project this value.
type PublicAuthSettings struct {
	Available                     bool               `json:"available"`
	FirstUser                     bool               `json:"first_user"`
	AllowRegister                 bool               `json:"allow_register"`
	RequireEmailOnRegister        bool               `json:"require_email_on_register"`
	RequireVerificationOnRegister bool               `json:"require_verification_on_register"`
	EmailRecoveryEnabled          bool               `json:"email_recovery_enabled"`
	LoginMethods                  []string           `json:"login_methods"`
	LoginMode                     string             `json:"login_mode"`
	AgreementTitle                string             `json:"agreement_title"`
	AgreementContent              string             `json:"agreement_content"`
	OIDCProviders                 []OidcProviderView `json:"oidc_providers"`
	LinuxDOEnabled                bool               `json:"linux_do_enabled"`
}

// OidcProviderView is one configured OIDC provider in the public snapshot. The
// id and label are both the provider name: the name is the only identity the
// auth UI may send back on the begin endpoint.
type OidcProviderView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
