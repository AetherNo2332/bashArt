package assembly_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitystore "bashart/backend/capability/identity/store"
	"bashart/backend/foundation/outbound"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func oauthProviderRow(t *testing.T, mutate func(map[string]any)) map[string]any {
	t.Helper()
	row := map[string]any{
		"name":          "oidc",
		"authorize_url": "https://idp.example.com/authorize",
		"token_url":     "https://idp.example.com/token",
		"redirect_url":  "https://app.example.com/cb",
		"client_id":     "client-1",
		"client_secret": "oidc-secret-1",
		"scopes":        "openid email",
		"issuer":        "https://idp.example.com",
		"jwks_url":      "https://idp.example.com/.well-known/jwks.json",
	}
	if mutate != nil {
		mutate(row)
	}
	return row
}

func oauthProvidersJSON(t *testing.T, rows ...map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("marshal provider table: %v", err)
	}
	return string(raw)
}

// TestOAuthProviders_DecodesClientSecretAndOIDCFields pins the I-1 fix: the
// environment JSON shape allows client_secret (api.Provider's json:"-" would
// silently drop it if decoded directly), plus issuer/jwks_url, and the runtime
// DTO still never serializes the secret.
func TestOAuthProviders_DecodesClientSecretAndOIDCFields(t *testing.T) {
	oidc := oauthProviderRow(t, nil)
	linuxdo := map[string]any{
		"name": "linuxdo", "authorize_url": "https://connect.linux.do/oauth2/authorize",
		"token_url": "https://connect.linux.do/oauth2/token", "user_info_url": "https://connect.linux.do/session/current.json",
		"redirect_url": "https://app.example.com/cb", "client_id": "linuxdo-1", "client_secret": "linuxdo-secret-1",
		"scopes": "read",
	}
	providers, warning, err := assembly.OAuthProviders(oauthProvidersJSON(t, oidc, linuxdo))
	if err != nil {
		t.Fatalf("OAuthProviders: %v", err)
	}
	if warning != "" {
		t.Fatalf("unexpected warning: %q", warning)
	}
	if len(providers) != 2 {
		t.Fatalf("providers = %d, want 2", len(providers))
	}
	got := providers[0]
	if got.Name != "oidc" || got.ClientID != "client-1" || got.Scopes != "openid email" {
		t.Fatalf("basic fields = %+v", got)
	}
	if got.ClientSecret != "oidc-secret-1" {
		t.Fatalf("ClientSecret = %q, want the configured env client_secret", got.ClientSecret)
	}
	if got.Issuer != "https://idp.example.com" || got.JWKSURL != "https://idp.example.com/.well-known/jwks.json" {
		t.Fatalf("OIDC fields = issuer %q jwks %q", got.Issuer, got.JWKSURL)
	}
	if got.AuthorizeURL != "https://idp.example.com/authorize" || got.TokenURL != "https://idp.example.com/token" || got.RedirectURL != "https://app.example.com/cb" {
		t.Fatalf("endpoint fields = %+v", got)
	}
	second := providers[1]
	if second.ClientSecret != "linuxdo-secret-1" || second.Issuer != "" || second.JWKSURL != "" {
		t.Fatalf("Linux.do row = %+v, want secret present and no OIDC mode", second)
	}

	// The runtime DTO must still hide the secret from every JSON projection.
	encoded, err := json.Marshal(providers)
	if err != nil {
		t.Fatalf("marshal providers: %v", err)
	}
	for _, secret := range []string{"oidc-secret-1", "linuxdo-secret-1"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("marshalling the provider table leaked %q: %s", secret, encoded)
		}
	}
}

func TestOAuthProviders_RejectsMalformedAndEmptyTables(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid_json": `[{"name":`,
		"empty_array":  `[]`,
		"null":         `null`,
		"not_an_array": `{"name":"oidc"}`,
	} {
		if _, _, err := assembly.OAuthProviders(raw); err == nil {
			t.Fatalf("%s: OAuthProviders accepted a bad table", name)
		}
	}
	providers, warning, err := assembly.OAuthProviders("   ")
	if err != nil {
		t.Fatalf("unset table = %v, want the disabled fallback", err)
	}
	if warning == "" || len(providers) != 1 || providers[0].Name != "disabled" {
		t.Fatalf("unset table = %+v, warning %q", providers, warning)
	}
	if providers[0].Issuer != "" || providers[0].JWKSURL != "" {
		t.Fatalf("disabled provider accidentally entered OIDC mode: %+v", providers[0])
	}
}

// TestOAuthProviders_BuildSlice1AcceptsValidAndRejectsInvalidConfig proves the
// composition root accepts the decoded table (secret + OIDC fields included) and
// fails closed at construction for malformed rows instead of starting with a
// silently broken provider.
func TestOAuthProviders_BuildSlice1AcceptsValidAndRejectsInvalidConfig(t *testing.T) {
	providers, _, err := assembly.OAuthProviders(oauthProvidersJSON(t, oauthProviderRow(t, nil)))
	if err != nil {
		t.Fatalf("OAuthProviders: %v", err)
	}
	deps := testDeps(t)
	deps.Identity.Providers = providers
	if _, err := assembly.BuildSlice1(deps); err != nil {
		t.Fatalf("BuildSlice1 rejected a valid OIDC provider table: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{"issuer_without_jwks", func(row map[string]any) { delete(row, "jwks_url") }, "OIDC mode requires both issuer and jwks url"},
		{"jwks_without_issuer", func(row map[string]any) { delete(row, "issuer") }, "OIDC mode requires both issuer and jwks url"},
		{"http_jwks", func(row map[string]any) { row["jwks_url"] = "http://idp.example.com/jwks" }, "jwks url must be an absolute https url"},
		{"http_token", func(row map[string]any) { row["token_url"] = "http://idp.example.com/token" }, "token url must be https"},
		{"missing_client_id", func(row map[string]any) { delete(row, "client_id") }, "has no client id"},
		{"missing_name", func(row map[string]any) { delete(row, "name") }, "needs at least one provider"},
		{"plain_row_without_userinfo", func(row map[string]any) {
			delete(row, "issuer")
			delete(row, "jwks_url")
			row["name"] = "linuxdo"
		}, "user_info url is not absolute"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad, _, err := assembly.OAuthProviders(oauthProvidersJSON(t, oauthProviderRow(t, tc.mutate)))
			if err != nil {
				t.Fatalf("OAuthProviders: %v", err)
			}
			deps := testDeps(t)
			deps.Identity.Providers = bad
			_, err = assembly.BuildSlice1(deps)
			if err == nil {
				t.Fatal("BuildSlice1 accepted an invalid OAuth provider table")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("BuildSlice1 error = %q, want it to contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// --- minimal OIDC signing helpers for the composition-level flow test ---

type oauthTestKey struct {
	kid string
	key *rsa.PrivateKey
}

func newOAuthTestKey(t *testing.T, kid string) *oauthTestKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return &oauthTestKey{kid: kid, key: key}
}

func (k *oauthTestKey) jwks(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "kid": k.kid, "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(k.key.PublicKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.key.PublicKey.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatalf("marshal jwks: %v", err)
	}
	return raw
}

func (k *oauthTestKey) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": k.kid})
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign id_token: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

type oauthTestKV struct{}

func (oauthTestKV) Exists(context.Context, string) (bool, error)                    { return false, nil }
func (oauthTestKV) Increment(context.Context, string, time.Duration) (int64, error) { return 1, nil }
func (oauthTestKV) Remember(context.Context, string, time.Duration) (bool, error)   { return true, nil }

type oauthTestMail struct{}

func (oauthTestMail) Deliver(context.Context, identityapi.Delivery) error { return nil }
func (oauthTestMail) EmailAllowed(context.Context, string) (bool, error)  { return true, nil }

// oauthTestPolicy 是测试用注册策略源：投影一组保守默认事实，不读配置。
type oauthTestPolicy struct{}

func (oauthTestPolicy) RegistrationPolicy(context.Context) (identityapi.RegistrationPolicy, error) {
	return identityapi.RegistrationPolicy{LoginMode: "modal"}, nil
}

// oauthTestAudit 是测试用审计台账写入器：不持久化，仅满足必填依赖。
type oauthTestAudit struct{}

func (oauthTestAudit) Append(context.Context, auditmodel.Entry) error { return nil }

// TestOAuthProviders_OIDCFlowSendsConfiguredClientSecret is the composition-level
// round trip for I-1: env JSON -> assembly.OAuthProviders -> real identity.New
// over a real SQLite store -> BeginOAuth -> token exchange. The injected fake
// egress serves the JWKS and asserts that the token request form carries the
// client_secret parsed from the environment table; the completed flow then
// creates the verified account and stores the PostgreSQL-safe issuer-scoped
// subject.
func TestOAuthProviders_OIDCFlowSendsConfiguredClientSecret(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	providers, _, err := assembly.OAuthProviders(oauthProvidersJSON(t, oauthProviderRow(t, nil)))
	if err != nil {
		t.Fatalf("OAuthProviders: %v", err)
	}
	provider := providers[0]
	if provider.ClientSecret != "oidc-secret-1" {
		t.Fatalf("provider.ClientSecret = %q, want oidc-secret-1", provider.ClientSecret)
	}

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "oauth-providers.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	st, err := identitystore.New(identitystore.Deps{
		DB: handle,
	})
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}

	key := newOAuthTestKey(t, "k1")
	jwks := key.jwks(t)
	var servedToken string
	var tokenForm url.Values
	fetch := func(_ context.Context, request identityapi.OutboundRequest) (*outbound.Response, error) {
		switch request.URL {
		case provider.JWKSURL:
			return &outbound.Response{Status: 200, Body: jwks}, nil
		case provider.TokenURL:
			form, err := url.ParseQuery(string(request.Body))
			if err != nil {
				return nil, err
			}
			tokenForm = form
			raw, err := json.Marshal(map[string]any{
				"access_token": "access-token-1", "token_type": "Bearer", "id_token": servedToken,
			})
			if err != nil {
				return nil, err
			}
			return &outbound.Response{Status: 200, Body: raw}, nil
		default:
			return nil, fmt.Errorf("unexpected outbound request %s %s", request.Method, request.URL)
		}
	}

	nextID := 0
	module, err := identity.New(identityapi.Deps{
		Directory: st, Registrar: st, Sessions: st, Identities: st, Codes: st, States: st,
		KV: oauthTestKV{}, Mail: oauthTestMail{},
		Policy: oauthTestPolicy{}, Audit: oauthTestAudit{}, Admin: st,
		Now:              func() time.Time { return now },
		NewID:            func() (string, error) { nextID++; return fmt.Sprintf("00000000-0000-7000-8000-%012d", nextID), nil },
		Fetch:            fetch,
		Rand:             rand.Reader,
		Providers:        providers,
		Scopes:           []string{"run"},
		GrantKeys:        [][]byte{bytes.Repeat([]byte("k"), 32)},
		RegistrationGate: func(context.Context) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("identity.New with assembly providers: %v", err)
	}
	// The OAuth admin gate needs an active administrator; bootstrap one through
	// the trusted in-process entry.
	if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	auth, err := module.BeginOAuth(ctx, identityapi.OAuthBegin{Provider: "oidc", NextPath: "/canvas", AcceptedTerms: true})
	if err != nil {
		t.Fatalf("BeginOAuth: %v", err)
	}
	parsed, err := url.Parse(auth.URL)
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}
	nonce := parsed.Query().Get("nonce")
	if nonce == "" {
		t.Fatalf("authorize url carries no nonce: %s", auth.URL)
	}
	servedToken = key.sign(t, map[string]any{
		"iss": "https://idp.example.com", "sub": "sub-42", "aud": "client-1", "nonce": nonce,
		"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(time.Hour).Unix(),
		"email": "new@example.com", "email_verified": true, "preferred_username": "newbie",
	})
	session, err := module.CompleteOAuth(ctx, identityapi.OAuthComplete{Provider: "oidc", Code: "auth-code-1", State: auth.State})
	if err != nil {
		t.Fatalf("CompleteOAuth: %v", err)
	}
	if session.UserID == "" {
		t.Fatalf("session = %+v", session)
	}
	if tokenForm == nil {
		t.Fatal("the token endpoint was never called")
	}
	if got := tokenForm.Get("client_secret"); got != "oidc-secret-1" {
		t.Fatalf("token request client_secret = %q, want the configured oidc-secret-1 (form=%v)", got, tokenForm)
	}
	if tokenForm.Get("code") != "auth-code-1" || tokenForm.Get("code_verifier") == "" || tokenForm.Get("client_id") != "client-1" {
		t.Fatalf("token request form = %v", tokenForm)
	}

	user, err := st.UserByLogin(ctx, "new@example.com")
	if err != nil {
		t.Fatalf("OIDC account not created: %v", err)
	}
	if user.EmailVerifiedAt.IsZero() {
		t.Fatal("verified OIDC account has no EmailVerifiedAt")
	}
	// The binding is issuer-scoped, NUL-free, and reads back from the real store.
	wantSubject := "https://idp.example.com\x1f" + base64.RawURLEncoding.EncodeToString([]byte("sub-42"))
	binding, found, err := st.FindByProvider(ctx, "oidc", wantSubject)
	if err != nil || !found {
		t.Fatalf("normalized binding = %+v found=%v err=%v", binding, found, err)
	}
	if binding.UserID != user.ID || binding.Subject != wantSubject {
		t.Fatalf("binding = %+v, want user %q subject %q", binding, user.ID, wantSubject)
	}
	if strings.ContainsRune(binding.Subject, '\x00') {
		t.Fatalf("stored OIDC subject contains NUL (PostgreSQL TEXT rejects 0x00): %q", binding.Subject)
	}
}
