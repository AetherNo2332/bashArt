// Package internal holds the pure OAuth plumbing: provider validation, PKCE,
// the authorization URL and the two HTTPS calls of the code exchange. Every
// request goes through the injected outbound client, so SSRF checks, the
// no-redirect rule and the body cap are guaranteed outside this package.
package internal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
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
	DisplayName   string
	Email         string
	EmailVerified bool
	AvatarURL     string
}

// NormalizeProviders trims names, drops empty rows and keeps the first row of a
// duplicated name.
func NormalizeProviders(in []api.OAuthProvider) []api.OAuthProvider {
	if len(in) == 0 {
		return nil
	}
	out := make([]api.OAuthProvider, 0, len(in))
	seen := map[string]bool{}
	for _, provider := range in {
		provider.Name = strings.ToLower(strings.TrimSpace(provider.Name))
		provider.AuthorizeURL = strings.TrimSpace(provider.AuthorizeURL)
		provider.TokenURL = strings.TrimSpace(provider.TokenURL)
		provider.UserInfoURL = strings.TrimSpace(provider.UserInfoURL)
		provider.RedirectURL = strings.TrimSpace(provider.RedirectURL)
		provider.Issuer = strings.TrimSpace(provider.Issuer)
		provider.JWKSURL = strings.TrimSpace(provider.JWKSURL)
		provider.Scopes = NormalizeScopes(provider.Scopes)
		if provider.Name == "" || seen[provider.Name] {
			continue
		}
		seen[provider.Name] = true
		out = append(out, provider)
	}
	return out
}

// NormalizeScopes trims, drops empty entries, removes duplicates (the first
// occurrence wins) and joins the scope list with a single space. It is the
// pure normalization applied to every provider row on the config read/write
// path (ruling S7); the raw value may separate scopes with spaces or commas.
func NormalizeScopes(raw string) string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r'
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	return strings.Join(out, " ")
}

// FindProvider resolves a provider name (case-insensitive).
func FindProvider(providers []api.OAuthProvider, name string) (api.OAuthProvider, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, provider := range providers {
		if provider.Name == name {
			return provider, true
		}
	}
	return api.OAuthProvider{}, false
}

// ValidateProvider rejects anything that could downgrade the transport: every
// endpoint must be an absolute HTTPS URL with a host and no embedded credentials.
func ValidateProvider(provider api.OAuthProvider) error {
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
		if parsed.Scheme != "https" &&
			!(label == "redirect" && parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
			return fmt.Errorf("%w: provider %q %s url must be https", api.ErrInvalid, provider.Name, label)
		}
		if parsed.User != nil {
			return fmt.Errorf("%w: provider %q %s url embeds credentials", api.ErrInvalid, provider.Name, label)
		}
	}
	return nil
}

// isLoopbackHost reports whether a parsed URL hostname names a loopback
// address. The redirect callback is the only endpoint allowed to stay on plain
// HTTP, and only when it points at a loopback interface (ruling S3); the other
// three endpoints still force HTTPS.
func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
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
func AuthorizeURL(provider api.OAuthProvider, state, challenge string) (string, error) {
	return AuthorizeURLWithNonce(provider, state, challenge, "")
}

// AuthorizeURLWithNonce is AuthorizeURL plus the OIDC nonce parameter. A plain
// OAuth2 row passes an empty nonce and keeps its query unchanged.
func AuthorizeURLWithNonce(provider api.OAuthProvider, state, challenge, nonce string) (string, error) {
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
	provider api.OAuthProvider, code, verifier string) (string, error) {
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
	provider api.OAuthProvider, code, verifier string) (TokenSet, error) {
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
	provider api.OAuthProvider, token string) (Profile, error) {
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
	claims, err := decodeClaims(response.Body)
	if err != nil {
		return Profile{}, err
	}
	node := unwrapCurrentUser(claims)
	profile := extractProfile(provider, node)
	profile.EmailVerified = claimBool(node, "email_verified")
	if profile.Subject == "" || profile.Subject == "0" {
		return Profile{}, fmt.Errorf("%w: provider profile has no subject", api.ErrDenied)
	}
	return profile, nil
}

// decodeClaims parses a JSON claim set into a nested map, keeping numbers as
// json.Number so a numeric subject / id is stringified instead of dropped.
func decodeClaims(body []byte) (map[string]any, error) {
	var claims map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&claims); err != nil {
		return nil, fmt.Errorf("%w: user info is not JSON", api.ErrUnavailable)
	}
	return claims, nil
}

// unwrapCurrentUser follows the Discourse {"current_user": {...}} envelope up to
// four levels while the outer node carries no subject of its own.
func unwrapCurrentUser(node map[string]any) map[string]any {
	for i := 0; i < 4; i++ {
		current, ok := node["current_user"].(map[string]any)
		if !ok {
			break
		}
		if claimValue(node, "sub") != "" || claimValue(node, "id") != "" {
			break
		}
		node = current
	}
	return node
}

// extractProfile resolves the five profile fields against the provider's
// configured claim paths (ruling S1). An empty configured path falls back to the
// provider's conventional claim keys; a path supports dot-separated nesting.
func extractProfile(provider api.OAuthProvider, claims map[string]any) Profile {
	return Profile{
		Subject:     firstClaim(claims, provider.SubjectField, "sub", "id"),
		Username:    firstClaim(claims, provider.UsernameField, "preferred_username", "username", "name"),
		DisplayName: firstClaim(claims, provider.DisplayNameField, "display_name", "name"),
		Email:       strings.ToLower(firstClaim(claims, provider.EmailField, "email")),
		AvatarURL:   firstClaim(claims, provider.AvatarField, "avatar_url", "picture"),
	}
}

// firstClaim reads the configured path first, then the static fallback keys in
// order, returning the first non-empty trimmed value.
func firstClaim(claims map[string]any, configured string, defaults ...string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		if value := claimValue(claims, configured); value != "" {
			return value
		}
	}
	for _, key := range defaults {
		if value := claimValue(claims, key); value != "" {
			return value
		}
	}
	return ""
}

// claimValue walks a dot-separated path through nested claim maps and returns
// the trimmed string form of the leaf. A missing node, a non-map interior or a
// non-scalar leaf yields "".
func claimValue(claims map[string]any, path string) string {
	path = strings.TrimSpace(path)
	if claims == nil || path == "" {
		return ""
	}
	var node any = claims
	for _, key := range strings.Split(path, ".") {
		key = strings.TrimSpace(key)
		if key == "" {
			return ""
		}
		next, ok := node.(map[string]any)
		if !ok {
			return ""
		}
		node, ok = next[key]
		if !ok {
			return ""
		}
	}
	return claimText(node)
}

func claimText(value any) string {
	switch leaf := value.(type) {
	case string:
		return strings.TrimSpace(leaf)
	case json.Number:
		return strings.TrimSpace(leaf.String())
	case int:
		return strconv.Itoa(leaf)
	case int64:
		return strconv.FormatInt(leaf, 10)
	case float64:
		if leaf == float64(int64(leaf)) {
			return strconv.FormatInt(int64(leaf), 10)
		}
		return strconv.FormatFloat(leaf, 'f', -1, 64)
	case bool:
		return ""
	default:
		return ""
	}
}

func claimBool(node map[string]any, key string) bool {
	value, ok := node[key]
	if !ok {
		return false
	}
	verified, ok := value.(bool)
	return ok && verified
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
