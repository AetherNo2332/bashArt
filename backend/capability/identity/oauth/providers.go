package oauth

// Provider names shipped in the threshold provider table. They are rows, not
// branches: a deployment can add another OIDC provider without touching code.
const (
	ProviderOIDC    = "oidc"
	ProviderLinuxDo = "linuxdo"
)
