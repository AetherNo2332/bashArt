// axis: identity.api.oauth | root: OAuthProvider

package api

import (
	"time"
)

// The provider row, the begin and complete requests and the redirect URL are one
// invariant: one PKCE authorization-code flow.

// Client authentication methods accepted at the OAuth token endpoint. They
// only take effect when the provider row carries a client secret; a public
// client (no secret) sends neither a secret form field nor an Authorization
// header regardless of the declared method.
const (
	// ClientAuthMethodPost sends client_id/client_secret in the form body.
	ClientAuthMethodPost = "client_secret_post"
	// ClientAuthMethodBasic sends client_id/client_secret in the HTTP
	// Authorization header using the Basic scheme (RFC 6749 §2.3.1).
	ClientAuthMethodBasic = "client_secret_basic"
)

// OAuthProvider is the injected OAuth/OIDC provider table. Linux.do is one row in
// this table, not a branch in the code.
type OAuthProvider struct {
	Name         string `json:"name"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	RedirectURL  string `json:"redirect_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"-"`
	// ClientAuthMethod selects how the token endpoint authenticates this
	// confidential client: ClientAuthMethodPost (the default when empty) or
	// ClientAuthMethodBasic. Any other value fails provider validation.
	ClientAuthMethod string `json:"client_auth_method,omitempty"`
	Scopes           string `json:"scopes"`
	// Issuer and JWKSURL switch the row into OIDC mode: the token endpoint's
	// id_token is verified against this issuer's JWKS (iss/aud/nonce/exp) and
	// the userinfo endpoint is not consulted. Both are empty for a plain OAuth2
	// provider (Linux.do); when either is set the other is required and the row
	// fails validation if it is missing. A flow in OIDC mode refuses a token
	// response without an id_token, and a non-OIDC row refuses a response that
	// unexpectedly carries one.
	Issuer  string `json:"issuer"`
	JWKSURL string `json:"jwks_url"`

	// Claim field paths (ruling S1) select the profile fields from the provider
	// claims / userinfo JSON. A path supports dot-separated nesting; an empty
	// field falls back to the provider's conventional claim keys.
	SubjectField       string `json:"subject_field,omitempty"`
	UsernameField      string `json:"username_field,omitempty"`
	DisplayNameField   string `json:"display_name_field,omitempty"`
	EmailField         string `json:"email_field,omitempty"`
	AvatarField        string `json:"avatar_field,omitempty"`
}

// OAuthBegin starts a federated login.
// seam: identity/oauth / 联邦登录发起端口入参（handler 构造），不出 wire
type OAuthBegin struct {
	Provider        string
	ReauthUserID    string
	ReauthSessionID string
	NextPath        string
	AcceptedTerms   bool
}

// AuthURL is the provider redirect the caller must send the browser to.
type AuthURL struct {
	URL       string    `json:"url"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

// OAuthComplete finishes a federated login. Fingerprint is the request evidence
// recorded on the resulting OAuth login event.
//
// CurrentPassword carries the account's current password for the rebind branch:
// an already-signed-in caller attaching another provider identity. It is ignored
// by plain login and registration flows. A password account must present it; a
// passwordless account is gated by the session re-authentication window instead.
// seam: identity/oauth / 联邦登录完成端口入参（handler 构造），不出 wire
type OAuthComplete struct {
	Provider        string
	Code            string
	State           string
	Fingerprint     RequestFingerprint
	CurrentPassword string
}
