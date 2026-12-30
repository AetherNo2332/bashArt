package assembly

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitysession "bashart/backend/capability/identity/session"
	identitystore "bashart/backend/capability/identity/store"
	identitysurface "bashart/backend/capability/identity/surface/http"
	"bashart/backend/capability/mail"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
)

// wireIdentity adapts the identity store, the shared KV, the mail capability
// and the optional affiliate registration binder.
func wireIdentity(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, auditModule *audit.Module, mailModule *mail.Module, promoterBinder *affiliateRegistrationBinder) (*identity.Module, http.Handler, error) {
	if deps.Identity.Outbound == nil {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.identity", "IdentityDeps.Outbound is required (foundation/outbound client)")
	}
	if len(deps.Identity.Providers) == 0 {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.identity", "IdentityDeps.Providers must contain at least one provider")
	}
	store, err := identitystore.New(identitystore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity.store", "identity store wiring failed", err)
	}
	rnd := deps.Identity.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	module, err := identity.New(identityapi.Deps{
		Directory:           store,
		Registrar:           store,
		Sessions:            store,
		Identities:          store,
		Codes:               store,
		States:              store,
		KV:                  identityKV{kv: deps.KV},
		Mail:                mailModule,
		PromoterBinder:      promoterBinder,
		SignupHook:          promoterBinder,
		Policy:              policySource{policy: policy},
		RatePolicy:          &identityPolicyStore{policy: policy},
		Audit:               auditModule,
		Admin:               store,
		Activity:            store,
		Now:                 now,
		NewID:               newID,
		Fetch:               identityFetch(deps.Identity.Outbound),
		Rand:                rnd,
		Providers:           deps.Identity.Providers,
		OAuthProviderSource: oauthProviderSource(policy, deps.Identity.Providers),
		Scopes:              deps.Identity.Scopes,
		GrantKeys:           deps.Identity.GrantKeys,
		AcceptedGrantKeys:   deps.Identity.AcceptedGrantKeys,
		RegistrationGate: func(ctx context.Context) (bool, error) {
			enabled, err := policy.Feature(ctx, policysettingsapi.KeySMSEmailRegistration)
			if errors.Is(err, policysettingsapi.ErrMissingKey) {
				return false, nil // unset switch = closed after the bootstrap account
			}
			return enabled, err
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity", "identity module wiring failed", err)
	}
	avatars := avatarStore{objects: deps.Assets.Objects, profile: module.Profile}
	handler, err := identitysurface.New(identitysurface.Deps{
		Auth: module, Issuer: module, Avatars: avatars, PublicSettings: module,
		Admin: module, Activity: module, Overview: module, Authorize: adminActor(module), Policy: module,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity.surface", "identity http wiring failed", err)
	}
	return module, handler, nil
}

// oauthProviderConfig is the decode-only wire shape of one row of
// BASHART_OAUTH_PROVIDERS_JSON. It exists because api.Provider is also a DTO
// that must never serialize its secret (ClientSecret has `json:"-"`): decoding
// the environment table straight into api.Provider would silently drop
// client_secret and leave a confidential OIDC client failing at the token
// endpoint. Decoding goes through this private type and mapping hands the
// secret to the runtime DTO, whose json:"-" keeps it out of every marshalled
// value. This type additionally redacts the secret from JSON encoding and from
// %v/%+v/%#v formatting so config values can never leak it accidentally.
type oauthProviderConfig struct {
	Name         string `json:"name"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	RedirectURL  string `json:"redirect_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// ClientAuthMethod selects client_secret_post (default) or
	// client_secret_basic at the token endpoint.
	ClientAuthMethod string `json:"client_auth_method"`
	Scopes           string `json:"scopes"`
	Issuer           string `json:"issuer"`
	JWKSURL          string `json:"jwks_url"`
}

func (c oauthProviderConfig) provider() identityapi.OAuthProvider {
	return identityapi.OAuthProvider{
		Name:             c.Name,
		AuthorizeURL:     c.AuthorizeURL,
		TokenURL:         c.TokenURL,
		UserInfoURL:      c.UserInfoURL,
		RedirectURL:      c.RedirectURL,
		ClientID:         c.ClientID,
		ClientSecret:     c.ClientSecret,
		ClientAuthMethod: c.ClientAuthMethod,
		Scopes:           c.Scopes,
		Issuer:           c.Issuer,
		JWKSURL:          c.JWKSURL,
	}
}

// MarshalJSON re-encodes the public fields only: client_secret is never
// serialized, even if a config value is logged or copied as JSON.
func (c oauthProviderConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name             string `json:"name"`
		AuthorizeURL     string `json:"authorize_url"`
		TokenURL         string `json:"token_url"`
		UserInfoURL      string `json:"user_info_url"`
		RedirectURL      string `json:"redirect_url"`
		ClientID         string `json:"client_id"`
		ClientAuthMethod string `json:"client_auth_method,omitempty"`
		Scopes           string `json:"scopes"`
		Issuer           string `json:"issuer"`
		JWKSURL          string `json:"jwks_url"`
	}{
		Name: c.Name, AuthorizeURL: c.AuthorizeURL, TokenURL: c.TokenURL,
		UserInfoURL: c.UserInfoURL, RedirectURL: c.RedirectURL, ClientID: c.ClientID,
		ClientAuthMethod: c.ClientAuthMethod, Scopes: c.Scopes, Issuer: c.Issuer, JWKSURL: c.JWKSURL,
	})
}

// String redacts the secret: formatting a config must never print it.
func (c oauthProviderConfig) String() string {
	return "oauthProviderConfig{name=" + strconv.Quote(c.Name) +
		", authorize_url=" + strconv.Quote(c.AuthorizeURL) +
		", token_url=" + strconv.Quote(c.TokenURL) +
		", user_info_url=" + strconv.Quote(c.UserInfoURL) +
		", redirect_url=" + strconv.Quote(c.RedirectURL) +
		", client_id=" + strconv.Quote(c.ClientID) +
		", client_secret=<redacted>" +
		", client_auth_method=" + strconv.Quote(c.ClientAuthMethod) +
		", scopes=" + strconv.Quote(c.Scopes) +
		", issuer=" + strconv.Quote(c.Issuer) +
		", jwks_url=" + strconv.Quote(c.JWKSURL) + "}"
}

func (c oauthProviderConfig) GoString() string { return c.String() }

// OAuthProviders decodes the federated provider table. Without configuration it
// returns the reserved .invalid provider, which can never resolve: OAuth stays
// wired but fail-closed instead of silently guessing a provider.
//
// The returned rows are identityapi.OAuthProvider values (ClientSecret json:"-"), so
// a caller that marshals them or logs them cannot expose the secret. Provider
// validity (HTTPS endpoints, complete OIDC issuer/JWKS pair, client id) is
// enforced fail-closed by identity.New at construction: a malformed table makes
// BuildSlice1 fail instead of starting with a silently broken provider.
func OAuthProviders(rawJSON string) ([]identityapi.OAuthProvider, string, error) {
	if strings.TrimSpace(rawJSON) == "" {
		return []identityapi.OAuthProvider{{
			Name:         "disabled",
			AuthorizeURL: "https://oauth.invalid/authorize",
			TokenURL:     "https://oauth.invalid/token",
			UserInfoURL:  "https://oauth.invalid/userinfo",
			RedirectURL:  "https://oauth.invalid/callback",
			ClientID:     "disabled",
			ClientSecret: "disabled",
			Scopes:       "openid profile email",
		}}, "BASHART_OAUTH_PROVIDERS_JSON is unset; OAuth is wired but unreachable (oauth.invalid)", nil
	}
	var configs []oauthProviderConfig
	if err := json.Unmarshal([]byte(rawJSON), &configs); err != nil {
		return nil, "", errclass.Wrap(errclass.ClassInvalid, "assembly.identity.providers", "provider table is not valid JSON", err)
	}
	if len(configs) == 0 {
		return nil, "", errclass.NewError(errclass.ClassInvalid, "assembly.identity.providers", "provider table is empty")
	}
	providers := make([]identityapi.OAuthProvider, 0, len(configs))
	for _, config := range configs {
		providers = append(providers, config.provider())
	}
	return providers, "", nil
}

type identityKV struct{ kv KV }

func (i identityKV) Increment(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return i.kv.Incr(ctx, key, 1, ttl)
}

func (i identityKV) Remember(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return i.kv.Remember(ctx, key, ttl)
}

// Exists reports whether a key is still recorded. The control-grant revocation
// marker is a short-lived KV presence flag, so a read failure must surface as
// an error (fail closed) rather than as "not revoked".
func (i identityKV) Exists(ctx context.Context, key string) (bool, error) {
	_, ok, err := i.kv.Get(ctx, key)
	return ok, err
}

// identityFetch adapts the neutral identity request onto the hardened outbound
// client: SSRF checks, the no-redirect rule, the body cap and the timeout all
// stay in foundation/outbound.
func identityFetch(client *outbound.Client) func(ctx context.Context, request identityapi.OutboundRequest) (*outbound.Response, error) {
	return func(ctx context.Context, request identityapi.OutboundRequest) (*outbound.Response, error) {
		if client == nil {
			return nil, errclass.NewError(errclass.ClassUnavailable, "assembly.identity.fetch", "no outbound client wired")
		}
		httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, bytes.NewReader(request.Body))
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInvalid, "assembly.identity.fetch", "build upstream request failed", err)
		}
		for key, value := range request.Header {
			httpRequest.Header.Set(key, value)
		}
		return client.Do(ctx, httpRequest)
	}
}

// avatarStore keeps profile avatar bytes in the object store under a versioned
// key. The current version comes from identity's own profile projection, so the
// surface needs no second table and the two capabilities stay decoupled: this
// adapter is the only place that knows both.
type avatarStore struct {
	objects assetsapi.Objects
	profile func(ctx context.Context, userID string) (identityapi.Profile, error)
}

func avatarKey(userID string, version int64) string {
	return "avatars/" + userID + "/" + strconv.FormatInt(version, 10) + ".png"
}

func (a avatarStore) Put(ctx context.Context, userID string, version int64, png []byte) error {
	if a.objects == nil {
		return errclass.NewError(errclass.ClassUnavailable, "assembly.identity.avatar", "no object store wired")
	}
	return a.objects.Put(ctx, avatarKey(userID, version), png)
}

func (a avatarStore) Load(ctx context.Context, userID string) ([]byte, bool, error) {
	if a.objects == nil || a.profile == nil {
		return nil, false, nil
	}
	profile, err := a.profile(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	if profile.AvatarVersion <= 0 {
		return nil, false, nil
	}
	body, err := a.objects.Read(ctx, avatarKey(userID, profile.AvatarVersion))
	if err != nil {
		// A missing object is a normal state (avatar never uploaded or pruned).
		// Any other read failure is a real storage fault and must surface to the
		// identity surface as unavailable rather than masquerade as no avatar.
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return body, true, nil
}

// Delete removes the stored avatar object for one user versioned by the
// profile version. A missing object is the already-deleted normal state: the
// delete is idempotent. Any other object-store failure propagates so the
// surface can report avatar storage as unavailable.
func (a avatarStore) Delete(ctx context.Context, userID string, version int64) error {
	if a.objects == nil {
		return errclass.NewError(errclass.ClassUnavailable, "assembly.identity.avatar", "no object store wired")
	}
	if err := a.objects.Delete(ctx, avatarKey(userID, version)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return nil
}

// sessionUserID is the cross-capability adapter for the assets write guard: the
// caller is always the account the identity module resolved, never a request field.
func sessionUserID(auth *identity.Module) func(r *http.Request) (string, bool) {
	return func(r *http.Request) (string, bool) {
		if auth == nil {
			return "", false
		}
		const bearer = "Bearer "
		if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
			token := strings.TrimSpace(strings.TrimPrefix(header, bearer))
			if token != "" {
				if principal, err := auth.ResolveSession(r.Context(), token); err == nil && principal.UserID != "" {
					return principal.UserID, true
				}
			}
		}
		cookie, err := r.Cookie(identitysession.CookieName)
		if err != nil || cookie.Value == "" {
			return "", false
		}
		principal, err := auth.ResolveSession(r.Context(), cookie.Value)
		if err != nil || principal.UserID == "" {
			return "", false
		}
		return principal.UserID, true
	}
}
