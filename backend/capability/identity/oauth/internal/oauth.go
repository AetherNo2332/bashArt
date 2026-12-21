// Package internal holds the pure OAuth plumbing: provider validation, PKCE,
// the authorization URL and the two HTTPS calls of the code exchange. Every
// request goes through the injected outbound client, so SSRF checks, the
// no-redirect rule and the body cap are guaranteed outside this package.
package internal

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

// Fetcher is the neutral egress signature this package produces requests for.
// The concrete transport (foundation/outbound, with its SSRF checks, no-redirect
// rule and body cap) is injected; this package never imports net/http.
type Fetcher func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error)

// Flow constants.
const (
	StateTTL         = 10 * time.Minute
	MaxStateTTL      = 15 * time.Minute
	MaxResponseBytes = 1 << 20
	MaxNextPath      = 512

	stateBytes    = 32
	verifierBytes = 32
)

// Profile is the verified third-party identity.
type Profile struct {
	Subject       string
	Username      string
	Email         string
	EmailVerified bool
	AvatarURL     string
}

// NormalizeProviders trims names, drops empty rows and keeps the first row of a
// duplicated name.
func NormalizeProviders(in []api.Provider) []api.Provider {
	if len(in) == 0 {
		return nil
	}
	out := make([]api.Provider, 0, len(in))
	seen := map[string]bool{}
	for _, provider := range in {
		provider.Name = strings.ToLower(strings.TrimSpace(provider.Name))
		provider.AuthorizeURL = strings.TrimSpace(provider.AuthorizeURL)
		provider.TokenURL = strings.TrimSpace(provider.TokenURL)
		provider.UserInfoURL = strings.TrimSpace(provider.UserInfoURL)
		provider.RedirectURL = strings.TrimSpace(provider.RedirectURL)
		provider.Issuer = strings.TrimSpace(provider.Issuer)
		provider.JWKSURL = strings.TrimSpace(provider.JWKSURL)
		if provider.Name == "" || seen[provider.Name] {
			continue
		}
		seen[provider.Name] = true
		out = append(out, provider)
	}
	return out
}

// FindProvider resolves a provider name (case-insensitive).
func FindProvider(providers []api.Provider, name string) (api.Provider, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, provider := range providers {
		if provider.Name == name {
			return provider, true
		}
	}
	return api.Provider{}, false
}

// ValidateProvider rejects anything that could downgrade the transport: every
// endpoint must be an absolute HTTPS URL with a host and no embedded credentials.
func ValidateProvider(provider api.Provider) error {
	if provider.Name == "" {
		return fmt.Errorf("%w: provider without a name", api.ErrInvalid)
	}
	if strings.TrimSpace(provider.ClientID) == "" {
		return fmt.Errorf("%w: provider %q has no client id", api.ErrInvalid, provider.Name)
	}
	switch provider.ClientAuthMethod {
	case "", api.ClientAuthMethodPost, api.ClientAuthMethodBasic:
	default:
		return fmt.Errorf("%w: provider %q has unsupported client auth method %q", api.ErrInvalid, provider.Name, provider.ClientAuthMethod)
	}
	oidc := IsOIDC(provider)
	if oidc {
		// OIDC mode is all-or-nothing: an issuer without a JWKS URL (or the
		// reverse) would either trust an unverified token or silently fall back
		// to userinfo, so construction fails closed instead.
		if strings.TrimSpace(provider.Issuer) == "" || strings.TrimSpace(provider.JWKSURL) == "" {
			return fmt.Errorf("%w: provider %q OIDC mode requires both issuer and jwks url", api.ErrInvalid, provider.Name)
		}
		for label, raw := range map[string]string{
			"issuer": provider.Issuer,
			"jwks":   provider.JWKSURL,
		} {
			parsed, err := url.Parse(raw)
			if err != nil || parsed.Host == "" || parsed.Scheme != "https" || parsed.User != nil {
				return fmt.Errorf("%w: provider %q %s url must be an absolute https url", api.ErrInvalid, provider.Name, label)
			}
		}
	}
	for label, raw := range map[string]string{
		"authorize": provider.AuthorizeURL,
		"token":     provider.TokenURL,
		"user_info": provider.UserInfoURL,
		"redirect":  provider.RedirectURL,
	} {
		if label == "user_info" && oidc && strings.TrimSpace(raw) == "" {
			continue // claims come from the verified id_token; userinfo is optional
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			return fmt.Errorf("%w: provider %q %s url is not absolute", api.ErrInvalid, provider.Name, label)
		}
		if parsed.Scheme != "https" {
			return fmt.Errorf("%w: provider %q %s url must be https", api.ErrInvalid, provider.Name, label)
		}
		if parsed.User != nil {
			return fmt.Errorf("%w: provider %q %s url embeds credentials", api.ErrInvalid, provider.Name, label)
		}
	}
	return nil
}

// NextPath accepts only a local path: no scheme, no protocol-relative form, no
// control characters. It is the open-redirect guard of the post-login bounce.
func NextPath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", nil
	}
	if len(path) > MaxNextPath {
		return "", fmt.Errorf("%w: next path is too long", api.ErrInvalid)
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return "", fmt.Errorf("%w: next path must be local", api.ErrInvalid)
	}
	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] == 0x7f {
			return "", fmt.Errorf("%w: next path carries control characters", api.ErrInvalid)
		}
	}
	return path, nil
}

// NewState mints the one-shot state, the PKCE verifier and its S256 challenge.
func NewState(rnd io.Reader) (state, verifier, challenge string, err error) {
	state, err = randomURL(rnd, stateBytes)
	if err != nil {
		return "", "", "", err
	}
	verifier, err = randomURL(rnd, verifierBytes)
	if err != nil {
		return "", "", "", err
	}
	challenge = Challenge(verifier)
	return state, verifier, challenge, nil
}

// NewNonce mints the OIDC nonce bound to one authorization-code state. It is a
// second independent 256-bit value, never derived from the state or verifier.
func NewNonce(rnd io.Reader) (string, error) {
	return randomURL(rnd, stateBytes)
}

// Challenge is base64url(sha256(verifier)) with no padding: PKCE S256.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Hash is the persisted form of a state value.
func Hash(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// AuthorizeURL builds the provider redirect, preserving any query the provider
// endpoint already carries.
func AuthorizeURL(provider api.Provider, state, challenge string) (string, error) {
	return AuthorizeURLWithNonce(provider, state, challenge, "")
}

// AuthorizeURLWithNonce is AuthorizeURL plus the OIDC nonce parameter. A plain
// OAuth2 row passes an empty nonce and keeps its query unchanged.
func AuthorizeURLWithNonce(provider api.Provider, state, challenge, nonce string) (string, error) {
	parsed, err := url.Parse(provider.AuthorizeURL)
	if err != nil {
		return "", fmt.Errorf("%w: authorize url is unparsable", api.ErrInvalid)
	}
	query := parsed.Query()
	query.Set("response_type", "code")
	query.Set("client_id", provider.ClientID)
	query.Set("redirect_uri", provider.RedirectURL)
	query.Set("state", state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	if provider.Scopes != "" {
		query.Set("scope", provider.Scopes)
	}
	if nonce != "" {
		query.Set("nonce", nonce)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

// TokenSet is the token endpoint answer: the access token plus, for OIDC rows,
// the id_token that must be verified before any claim is trusted.
type TokenSet struct {
	AccessToken string
	IDToken     string
	TokenType   string
}

// ExchangeCode redeems the authorization code at the token endpoint.
func ExchangeCode(ctx context.Context, fetch Fetcher,
	provider api.Provider, code, verifier string) (string, error) {
	set, err := ExchangeCodeSet(ctx, fetch, provider, code, verifier)
	if err != nil {
		return "", err
	}
	return set.AccessToken, nil
}

// ExchangeCodeSet redeems the authorization code and returns both tokens. An
// OIDC row reads the id_token (and only it); a plain OAuth2 row reads the
// access token for userinfo. A token response that carries no access token is
// still refused uniformly.
func ExchangeCodeSet(ctx context.Context, fetch Fetcher,
	provider api.Provider, code, verifier string) (TokenSet, error) {
	if verifier == "" {
		return TokenSet{}, fmt.Errorf("%w: state carries no PKCE verifier", api.ErrDenied)
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", provider.RedirectURL)
	form.Set("client_id", provider.ClientID)
	form.Set("code_verifier", verifier)
	header := map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	}
	switch provider.ClientAuthMethod {
	case "", api.ClientAuthMethodPost:
		if provider.ClientSecret != "" {
			form.Set("client_secret", provider.ClientSecret)
		}
	case api.ClientAuthMethodBasic:
		// RFC 6749 §2.3.1: the client id and secret are form-urlencoded before
		// being joined and base64-encoded into the Basic credentials.
		if provider.ClientSecret != "" {
			credentials := url.QueryEscape(provider.ClientID) + ":" + url.QueryEscape(provider.ClientSecret)
			header["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credentials))
		}
	default:
		return TokenSet{}, fmt.Errorf("%w: provider %q has unsupported client auth method %q", api.ErrInvalid, provider.Name, provider.ClientAuthMethod)
	}
	request := api.OutboundRequest{
		Method: "POST",
		URL:    provider.TokenURL,
		Header: header,
		Body:   []byte(form.Encode()),
	}
	response, err := fetch(ctx, request)
	if err != nil {
		return TokenSet{}, fmt.Errorf("%w: token request failed", api.ErrUnavailable)
	}
	if err := checkResponse(response); err != nil {
		return TokenSet{}, err
	}
	var wire struct {
		AccessToken      string `json:"access_token"`
		IDToken          string `json:"id_token"`
		TokenType        string `json:"token_type"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(response.Body, &wire); err != nil {
		return TokenSet{}, fmt.Errorf("%w: token response is not JSON", api.ErrUnavailable)
	}
	if wire.Error != "" || wire.AccessToken == "" {
		return TokenSet{}, fmt.Errorf("%w: token exchange refused", api.ErrDenied)
	}
	return TokenSet{AccessToken: wire.AccessToken, IDToken: wire.IDToken, TokenType: wire.TokenType}, nil
}

// FetchProfile reads the provider profile with the bearer token. The subject is
// required: a provider answer without one cannot identify anybody.
func FetchProfile(ctx context.Context, fetch Fetcher,
	provider api.Provider, token string) (Profile, error) {
	request := api.OutboundRequest{
		Method: "GET",
		URL:    provider.UserInfoURL,
		Header: map[string]string{
			"Authorization": "Bearer " + token,
			"Accept":        "application/json",
		},
	}
	response, err := fetch(ctx, request)
	if err != nil {
		return Profile{}, fmt.Errorf("%w: user info request failed", api.ErrUnavailable)
	}
	if err := checkResponse(response); err != nil {
		return Profile{}, err
	}
	var wire userInfo
	if err := json.Unmarshal(response.Body, &wire); err != nil {
		return Profile{}, fmt.Errorf("%w: user info is not JSON", api.ErrUnavailable)
	}
	return wire.profile()
}

// userInfo tolerates the shapes the providers actually return: flat OIDC claims
// and Discourse's {"current_user": {...}} envelope.
type userInfo struct {
	Sub               string          `json:"sub"`
	ID                json.RawMessage `json:"id"`
	Username          string          `json:"username"`
	PreferredUsername string          `json:"preferred_username"`
	Name              string          `json:"name"`
	Email             string          `json:"email"`
	EmailVerified     bool            `json:"email_verified"`
	Picture           string          `json:"picture"`
	AvatarURL         string          `json:"avatar_url"`
	CurrentUser       *userInfo       `json:"current_user"`
}

func (u userInfo) profile() (Profile, error) {
	node := u
	for i := 0; i < 4 && node.CurrentUser != nil && node.Sub == "" && len(node.ID) == 0; i++ {
		node = *node.CurrentUser
	}
	subject := strings.TrimSpace(node.Sub)
	if subject == "" && len(node.ID) > 0 {
		subject = strings.Trim(string(node.ID), `"`)
	}
	if subject == "" || subject == "0" {
		return Profile{}, fmt.Errorf("%w: provider profile has no subject", api.ErrDenied)
	}
	username := node.PreferredUsername
	if username == "" {
		username = node.Username
	}
	if username == "" {
		username = node.Name
	}
	avatar := node.AvatarURL
	if avatar == "" {
		avatar = node.Picture
	}
	return Profile{
		Subject:       subject,
		Username:      username,
		Email:         strings.ToLower(strings.TrimSpace(node.Email)),
		EmailVerified: node.EmailVerified,
		AvatarURL:     avatar,
	}, nil
}

func checkResponse(response *outbound.Response) error {
	if response == nil {
		return fmt.Errorf("%w: empty provider response", api.ErrUnavailable)
	}
	if len(response.Body) > MaxResponseBytes {
		return fmt.Errorf("%w: provider response exceeds %d bytes", api.ErrUnavailable, MaxResponseBytes)
	}
	switch {
	case response.Status >= 200 && response.Status < 300:
		return nil
	case response.Status >= 500:
		return fmt.Errorf("%w: provider answered %d", api.ErrUnavailable, response.Status)
	default:
		return fmt.Errorf("%w: provider refused with %d", api.ErrDenied, response.Status)
	}
}

func randomURL(rnd io.Reader, size int) (string, error) {
	if rnd == nil {
		return "", fmt.Errorf("%w: no entropy source", api.ErrInvalid)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(rnd, buf); err != nil {
		return "", fmt.Errorf("%w: entropy: %v", api.ErrUnavailable, err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// StoreError wraps a persistence failure in the capability's sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrUnauthenticated) ||
		errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrConflict) ||
		errors.Is(err, api.ErrRateLimited) || errors.Is(err, api.ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
}
