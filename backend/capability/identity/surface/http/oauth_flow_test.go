// OIDC / OAuth state-cookie wire tests. Like register_flow_test.go they run the
// real module, the real SQLite store and the real HTTP handler; the only fake is
// the injected outbound egress that serves the provider's JWKS and token
// endpoint (so the RSA signature verification itself is real stdlib crypto).
package http_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

const (
	oauthStateCookieName = "__Host-bashart-oidc-state"
	oidcIssuer           = "https://idp.example.com"
)

func oidcFlowProvider() api.OAuthProvider {
	provider := flowProvider()
	provider.Issuer = oidcIssuer
	provider.JWKSURL = oidcIssuer + "/.well-known/jwks.json"
	return provider
}

// linuxdoFlowProvider is the plain OAuth2 (non-OIDC) row: no issuer/JWKS, so
// claims come from the unsigned userinfo profile, which carries no
// email_verified field at all.
func linuxdoFlowProvider() api.OAuthProvider {
	provider := flowProvider()
	provider.Name = "linuxdo"
	provider.AuthorizeURL = "https://connect.linux.do/oauth2/authorize"
	provider.TokenURL = "https://connect.linux.do/oauth2/token"
	provider.UserInfoURL = "https://connect.linux.do/session/current.json"
	return provider
}

func b64u(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

// oidcSubject is the canonical OIDC identity binding key: issuer + 0x1f +
// base64url(sub). It must stay identical to oauth/internal.NormalizeSubject and
// must never contain a NUL byte (PostgreSQL TEXT rejects 0x00).
func oidcSubject(sub string) string {
	return oidcIssuer + "\x1f" + b64u([]byte(sub))
}

type testOIDCKey struct {
	kid string
	key *rsa.PrivateKey
}

func newTestOIDCKey(t *testing.T, kid string) *testOIDCKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return &testOIDCKey{kid: kid, key: key}
}

func (k *testOIDCKey) jwks(t *testing.T) []byte {
	t.Helper()
	document := map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "kid": k.kid, "use": "sig", "alg": "RS256",
		"n": b64u(k.key.PublicKey.N.Bytes()),
		"e": b64u(big.NewInt(int64(k.key.PublicKey.E)).Bytes()),
	}}}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal jwks: %v", err)
	}
	return raw
}

func (k *testOIDCKey) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": k.kid})
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signingInput := b64u(header) + "." + b64u(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign id_token: %v", err)
	}
	return signingInput + "." + b64u(signature)
}

func oidcTokenClaims(now time.Time, nonce, email string, verified bool) map[string]any {
	return map[string]any{
		"iss": oidcIssuer, "sub": "sub-42", "aud": "client-1", "nonce": nonce,
		"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(time.Hour).Unix(),
		"email": email, "email_verified": verified,
		"preferred_username": "newbie", "picture": "https://img.example.com/a.png",
	}
}

// installOIDCFetch serves the provider's JWKS and token endpoint. servedToken is
// read at token-exchange time so each test can sign with the nonce it got from
// the begin redirect.
func installOIDCFetch(t *testing.T, h *flowHarness, key *testOIDCKey, servedToken *string) {
	t.Helper()
	jwks := key.jwks(t)
	provider := oidcFlowProvider()
	h.fetch = func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
		switch request.URL {
		case provider.JWKSURL:
			return &outbound.Response{Status: http.StatusOK, Body: jwks}, nil
		case provider.TokenURL:
			raw, err := json.Marshal(map[string]any{
				"access_token": "access-token-1", "token_type": "Bearer", "id_token": *servedToken,
			})
			if err != nil {
				return nil, err
			}
			return &outbound.Response{Status: http.StatusOK, Body: raw}, nil
		default:
			return nil, fmt.Errorf("unexpected outbound request %s %s", request.Method, request.URL)
		}
	}
}

type oauthBeginResponse struct {
	URL       string    `json:"url"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

func oauthCookieNamed(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == oauthStateCookieName {
			return cookie
		}
	}
	t.Fatalf("no %s cookie in response (Set-Cookie: %v)", oauthStateCookieName, rec.Result().Header.Values("Set-Cookie"))
	return nil
}

func beginOIDC(t *testing.T, h *flowHarness, withCookie *http.Cookie) (oauthBeginResponse, *http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	rec := h.post("/identity/oauth/begin", map[string]any{
		"provider": "oidc", "next_path": "/canvas", "accepted_terms": true,
	}, withCookie)
	expectStatus(t, rec, http.StatusOK)
	var body oauthBeginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("begin response is not JSON: %q", rec.Body.String())
	}
	if body.URL == "" || body.State == "" {
		t.Fatalf("begin response = %+v", body)
	}
	return body, oauthCookieNamed(t, rec), rec
}

func nonceFromAuthURL(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}
	nonce := parsed.Query().Get("nonce")
	if nonce == "" {
		t.Fatalf("authorize url carries no nonce: %s", raw)
	}
	return nonce
}

func completeOIDC(h *flowHarness, state string, cookie *http.Cookie) *httptest.ResponseRecorder {
	return h.post("/identity/oauth/complete", map[string]any{
		"provider": "oidc", "code": "auth-code-1", "state": state,
	}, cookie)
}

func assertNoAccount(t *testing.T, h *flowHarness, email string) {
	t.Helper()
	if _, err := h.store.UserByLogin(context.Background(), email); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("account %q exists after a refused OIDC flow: %v", email, err)
	}
}

func TestBeginOAuth_SetsStateCookie(t *testing.T) {
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()

	body, cookie, rec := beginOIDC(t, h, nil)
	if cookie.Name != oauthStateCookieName {
		t.Fatalf("cookie name = %q", cookie.Name)
	}
	if cookie.Path != "/" || cookie.Domain != "" || !cookie.Secure || !cookie.HttpOnly ||
		cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 {
		t.Fatalf("oauth state cookie policy = %+v", cookie)
	}
	var line string
	for _, value := range rec.Result().Header.Values("Set-Cookie") {
		if strings.HasPrefix(value, oauthStateCookieName+"=") {
			line = value
		}
	}
	for _, want := range []string{"Path=/", "HttpOnly", "Secure", "SameSite=Lax", "Max-Age=600"} {
		if !strings.Contains(line, want) {
			t.Fatalf("state cookie Set-Cookie missing %q: %q", want, line)
		}
	}
	// The value is "<state>.<server-side expiry>"; it must start with the state
	// the body returned so the browser-bound value matches the one the client
	// presents on completion.
	if !strings.HasPrefix(cookie.Value, body.State+".") {
		t.Fatalf("state cookie value = %q, body state = %q", cookie.Value, body.State)
	}
	parsed, err := url.Parse(body.URL)
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}
	if parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorize url lost PKCE: %s", body.URL)
	}
	if nonce := parsed.Query().Get("nonce"); nonce == "" || nonce == body.State {
		t.Fatalf("authorize nonce = %q, want a fresh value distinct from the state", nonce)
	}
}

func TestCompleteOAuth_StateMismatchRejected(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	body, cookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, body.URL)

	// Missing cookie.
	rec := completeOIDC(h, body.State, nil)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	// A different state with a valid cookie.
	rec = completeOIDC(h, "mismatch-"+body.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	// A cookie whose embedded server-side expiry is in the past (Max-Age ignored).
	expired := &http.Cookie{
		Name: oauthStateCookieName, Value: body.State + ".1", Path: "/", Secure: true,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
	rec = completeOIDC(h, body.State, expired)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	// The real CSRF case: a *valid* state from another begin, with a token whose
	// nonce matches that state, but the browser still holds the first begin's
	// cookie. The module alone would accept state+nonce; only the cookie binding
	// rejects it.
	otherBody, otherCookie, _ := beginOIDC(t, h, nil)
	otherNonce := nonceFromAuthURL(t, otherBody.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, otherNonce, "other@example.com", true))
	rec = completeOIDC(h, otherBody.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "other@example.com")
	// And the reverse: the first state with the second cookie.
	rec = completeOIDC(h, body.State, otherCookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "new@example.com")

	// The matching state + its own cookie + a validly signed token succeeds and
	// clears the one-shot state cookie while issuing the session cookie.
	servedToken = key.sign(t, oidcTokenClaims(h.now, nonce, "new@example.com", true))
	rec = completeOIDC(h, body.State, cookie)
	expectStatus(t, rec, http.StatusOK)
	sessionCookie(t, rec)
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == oauthStateCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("oauth state cookie was not cleared after a successful completion")
	}
	// The state is one-shot: replaying the completed state is refused.
	rec = completeOIDC(h, body.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
}

func TestOIDC_RejectsInvalidIDTokenSignature(t *testing.T) {
	trusted := newTestOIDCKey(t, "k1")
	forger := newTestOIDCKey(t, "k1") // same kid, different key material
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, trusted, &servedToken)

	body, cookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = forger.sign(t, oidcTokenClaims(h.now, nonce, "forged@example.com", true))
	rec := completeOIDC(h, body.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "forged@example.com")
	if _, found, err := h.store.FindByProvider(context.Background(), "oidc", oidcSubject("sub-42")); err != nil || found {
		t.Fatalf("an identity binding was created for a forged token: found=%v err=%v", found, err)
	}

	// A payload swapped after signing (same header/signature, different claims)
	// is refused as well.
	body2, cookie2, _ := beginOIDC(t, h, nil)
	nonce2 := nonceFromAuthURL(t, body2.URL)
	parts := strings.Split(trusted.sign(t, oidcTokenClaims(h.now, nonce2, "tampered@example.com", true)), ".")
	swapped, err := json.Marshal(oidcTokenClaims(h.now, nonce2, "attacker@example.com", true))
	if err != nil {
		t.Fatalf("marshal swapped claims: %v", err)
	}
	servedToken = parts[0] + "." + b64u(swapped) + "." + parts[2]
	rec = completeOIDC(h, body2.State, cookie2)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "attacker@example.com")
}

func TestOIDC_UnverifiedEmailDoesNotCreateAccount(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	body, cookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, nonce, "unverified@example.com", false))
	rec := completeOIDC(h, body.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "unverified@example.com")
	if _, found, err := h.store.FindByProvider(context.Background(), "oidc", oidcSubject("sub-42")); err != nil || found {
		t.Fatalf("an identity binding was created from an unverified email: found=%v err=%v", found, err)
	}
}

// TestLinuxDo_NewAccountWithoutEmailVerifiedStillCreates pins the I-2 rule: the
// OIDC email_verified admission gate applies only to the signature-verified
// id_token path. Linux.do's userinfo fixture carries no email_verified field, so
// a new account must still be created under the pre-T2.4 semantics (an
// unverified address, EmailVerifiedAt zero) instead of being refused with 403.
func TestLinuxDo_NewAccountWithoutEmailVerifiedStillCreates(t *testing.T) {
	provider := linuxdoFlowProvider()
	h := newFlowHarnessWith(t, provider)
	h.gateEnabled = true
	h.bootstrapAdmin()
	h.fetch = func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
		switch request.URL {
		case provider.TokenURL:
			return &outbound.Response{Status: http.StatusOK, Body: []byte(`{"access_token":"access-1","token_type":"Bearer"}`)}, nil
		case provider.UserInfoURL:
			// Verbatim Linux.do fixture: current_user envelope, no email_verified.
			return &outbound.Response{Status: http.StatusOK, Body: []byte(`{"current_user":{"id":42,"username":"linuxdo_alice","email":"alice@linux.do"}}`)}, nil
		default:
			return nil, fmt.Errorf("unexpected outbound request %s %s", request.Method, request.URL)
		}
	}

	rec := h.post("/identity/oauth/begin", map[string]any{
		"provider": "linuxdo", "next_path": "/canvas", "accepted_terms": true,
	}, nil)
	expectStatus(t, rec, http.StatusOK)
	var begun oauthBeginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &begun); err != nil {
		t.Fatalf("begin response is not JSON: %q", rec.Body.String())
	}
	cookie := oauthCookieNamed(t, rec)
	rec = h.post("/identity/oauth/complete", map[string]any{
		"provider": "linuxdo", "code": "auth-code-1", "state": begun.State,
	}, cookie)
	expectStatus(t, rec, http.StatusOK)
	session := sessionCookie(t, rec)

	ctx := context.Background()
	user, err := h.store.UserByLogin(ctx, "alice@linux.do")
	if err != nil {
		t.Fatalf("Linux.do new account without email_verified was not created: %v", err)
	}
	if !user.EmailVerifiedAt.IsZero() {
		t.Fatalf("Linux.do userinfo has no email_verified claim; EmailVerifiedAt = %s, want zero", user.EmailVerifiedAt)
	}
	if user.Role != "user" {
		t.Fatalf("role = %q, want user", user.Role)
	}
	// Non-OIDC subjects stay raw (there is no issuer to scope them).
	binding, found, err := h.store.FindByProvider(ctx, "linuxdo", "42")
	if err != nil || !found || binding.UserID != user.ID {
		t.Fatalf("Linux.do binding = %+v found=%v err=%v", binding, found, err)
	}
	rec = h.get("/identity/profile", session)
	expectStatus(t, rec, http.StatusOK)
	var profile struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatalf("profile body: %v", err)
	}
	if profile.Email != "alice@linux.do" || profile.EmailVerified {
		t.Fatalf("Linux.do profile = %+v, want unverified alice@linux.do", profile)
	}
}

func TestOIDC_VerifiedEmailCreatesAccountWithNormalizedSubject(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	body, cookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, nonce, "New@Example.com", true))
	rec := completeOIDC(h, body.State, cookie)
	expectStatus(t, rec, http.StatusOK)
	session := sessionCookie(t, rec)

	ctx := context.Background()
	user, err := h.store.UserByLogin(ctx, "new@example.com")
	if err != nil {
		t.Fatalf("OIDC account not created: %v", err)
	}
	if user.EmailVerifiedAt.IsZero() {
		t.Fatal("a verified OIDC address produced an unverified account")
	}
	if user.Role != "user" {
		t.Fatalf("role = %q, want user", user.Role)
	}
	// The subject is issuer-scoped and PostgreSQL-safe: issuer 0x1f base64url(sub),
	// never the raw sub alone and never a NUL byte.
	binding, found, err := h.store.FindByProvider(ctx, "oidc", oidcSubject("sub-42"))
	if err != nil || !found {
		t.Fatalf("issuer-normalized binding = %+v found=%v err=%v", binding, found, err)
	}
	if binding.UserID != user.ID {
		t.Fatalf("binding user = %q, want %q", binding.UserID, user.ID)
	}
	if strings.ContainsRune(binding.Subject, '\x00') {
		t.Fatalf("stored binding subject contains NUL (PostgreSQL TEXT rejects 0x00): %q", binding.Subject)
	}
	if binding.Subject != oidcSubject("sub-42") {
		t.Fatalf("stored binding subject = %q, want %q", binding.Subject, oidcSubject("sub-42"))
	}
	if _, found, err := h.store.FindByProvider(ctx, "oidc", "sub-42"); err != nil || found {
		t.Fatalf("raw (un-normalized) subject was stored as a binding: found=%v err=%v", found, err)
	}
	if _, found, err := h.store.FindByProvider(ctx, "oidc", oidcIssuer+"\x00sub-42"); err != nil || found {
		t.Fatalf("legacy NUL-separated subject was stored as a binding: found=%v err=%v", found, err)
	}

	rec = h.get("/identity/profile", session)
	expectStatus(t, rec, http.StatusOK)
	var profile struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatalf("profile body: %v", err)
	}
	if profile.Email != "new@example.com" || !profile.EmailVerified {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestOIDC_RejectsWrongNonce(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	body, cookie, _ := beginOIDC(t, h, nil)
	servedToken = key.sign(t, oidcTokenClaims(h.now, "not-the-state-nonce", "nonce@example.com", true))
	rec := completeOIDC(h, body.State, cookie)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	assertNoAccount(t, h, "nonce@example.com")
}

// TestOIDC_ReauthFromSignedInSessionOpensPasswordlessReauth closes the passwordless reauthentication
// gap: beginning OAuth from a signed-in session binds the state row to that
// user+session, and completing it marks the new session reauthenticated so a
// passwordless (federated) account can request a change-email code.
func TestOIDC_ReauthFromSignedInSessionOpensPasswordlessReauth(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	// Create the passwordless federated account through an anonymous flow.
	body, cookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, nonce, "new@example.com", true))
	rec := completeOIDC(h, body.State, cookie)
	expectStatus(t, rec, http.StatusOK)
	first := sessionCookie(t, rec)

	// Start a second flow from the signed-in session: the state row carries the
	// reauth user + session.
	reauthBody, reauthCookie, _ := beginOIDC(t, h, first)
	reauthNonce := nonceFromAuthURL(t, reauthBody.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, reauthNonce, "new@example.com", true))
	rec = completeOIDC(h, reauthBody.State, reauthCookie)
	expectStatus(t, rec, http.StatusOK)
	second := sessionCookie(t, rec)

	sum := sha256.Sum256([]byte(second.Value))
	stored, err := h.store.ByTokenHash(context.Background(), hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatalf("read reauth session row: %v", err)
	}
	if stored.ReauthenticatedAt.IsZero() {
		t.Fatal("the reauthenticating OAuth session carries no stored ReauthenticatedAt")
	}

	rec = h.post("/identity/codes", map[string]any{
		"target": "new-address@example.com", "channel": "email", "purpose": "change_email",
	}, second)
	expectStatus(t, rec, http.StatusAccepted)

	// An anonymous OAuth login of the same binding does not open the window.
	anonBody, anonCookie, _ := beginOIDC(t, h, nil)
	anonNonce := nonceFromAuthURL(t, anonBody.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, anonNonce, "new@example.com", true))
	rec = completeOIDC(h, anonBody.State, anonCookie)
	expectStatus(t, rec, http.StatusOK)
	anon := sessionCookie(t, rec)
	sum = sha256.Sum256([]byte(anon.Value))
	anonStored, err := h.store.ByTokenHash(context.Background(), hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatalf("read anonymous session row: %v", err)
	}
	if !anonStored.ReauthenticatedAt.IsZero() {
		t.Fatalf("an anonymous OAuth login set ReauthenticatedAt = %s", anonStored.ReauthenticatedAt)
	}
}

// oidcClaimsWithSub is oidcTokenClaims with a caller-chosen subject, so a rebind
// test can serve a provider identity that is not bound yet.
func oidcClaimsWithSub(now time.Time, nonce, email string, verified bool, sub string) map[string]any {
	claims := oidcTokenClaims(now, nonce, email, verified)
	claims["sub"] = sub
	return claims
}

// TestOAuthRebind_BindsAdditionalProviderToSignedInPasswordAccount completes the
// rebind branch end to end: a signed-in password account attaches a fresh
// provider identity after presenting the current password. The existing account
// is reused; no second account is created and the existing credentials survive.
func TestOAuthRebind_BindsAdditionalProviderToSignedInPasswordAccount(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	adminCookie := h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	// The begin call carries the admin session, so the state row binds this flow
	// to that account and its session.
	body, cookie, _ := beginOIDC(t, h, adminCookie)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = key.sign(t, oidcClaimsWithSub(h.now, nonce, "rebind@example.com", true, "sub-rebind"))

	rec := h.post("/identity/oauth/complete", map[string]any{
		"provider": "oidc", "code": "auth-code-1", "state": body.State,
		"current_password": "root-password-1",
	}, cookie)
	expectStatus(t, rec, http.StatusOK)
	sessionCookie(t, rec)

	ctx := context.Background()
	admin, err := h.store.UserByLogin(ctx, "root@example.com")
	if err != nil {
		t.Fatalf("admin account: %v", err)
	}
	binding, found, err := h.store.FindByProvider(ctx, "oidc", oidcSubject("sub-rebind"))
	if err != nil || !found || binding.UserID != admin.ID {
		t.Fatalf("rebind binding = %+v found=%v err=%v, owner = %q", binding, found, err, admin.ID)
	}
	// The provider address is not a second account: the rebind never mints one.
	if _, err := h.store.UserByLogin(ctx, "rebind@example.com"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("rebind created an account for rebind@example.com: %v", err)
	}
	if admin.PasswordHash == "" {
		t.Fatal("rebind dropped the account password hash")
	}
}

// TestOAuthRebind_WrongPasswordRefused keeps the password gate closed: a wrong
// current password fails closed, leaves the account untouched and writes no
// provider binding.
func TestOAuthRebind_WrongPasswordRefused(t *testing.T) {
	key := newTestOIDCKey(t, "k1")
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	adminCookie := h.bootstrapAdmin()
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)

	body, cookie, _ := beginOIDC(t, h, adminCookie)
	nonce := nonceFromAuthURL(t, body.URL)
	servedToken = key.sign(t, oidcClaimsWithSub(h.now, nonce, "rebind@example.com", true, "sub-rebind"))

	rec := h.post("/identity/oauth/complete", map[string]any{
		"provider": "oidc", "code": "auth-code-1", "state": body.State,
		"current_password": "wrong-password-1",
	}, cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")

	ctx := context.Background()
	if _, found, err := h.store.FindByProvider(ctx, "oidc", oidcSubject("sub-rebind")); err != nil || found {
		t.Fatalf("refused rebind wrote a binding: found=%v err=%v", found, err)
	}
}
