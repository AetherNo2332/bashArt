//go:build pg_live

package assembly_test

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/assembly"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitystore "bashart/backend/capability/identity/store"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// TestPG_Live_IdentityOIDCCompleteAndSubjectRoundTrip is the real-PostgreSQL
// proof for the OIDC complete/subject round-trip fixes:
//
//   - OIDC provider config parsed from the env JSON (client_secret included)
//     completes a full BeginOAuth -> JWKS/id_token verification -> CompleteOAuth
//     flow against a real PostgreSQL store, creating the account and storing the
//     normalized binding subject `issuer\x1fbase64url(sub)` (no NUL; PG TEXT
//     accepts 0x1f);
//   - the old `issuer\x00sub` encoding is rejected by PostgreSQL itself
//     (SQLSTATE 22021 invalid byte sequence 0x00), which is the C1 failure the
//     SQLite-only tests could not see.
//
// Run with: BASHART_TEST_PG_DSN=postgres://... go test -tags pg_live ./assembly -run TestPG_Live_IdentityOIDCCompleteAndSubjectRoundTrip -count=1 -v
func TestPG_Live_IdentityOIDCCompleteAndSubjectRoundTrip(t *testing.T) {
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN not set")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations on postgres: %v", err)
	}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	st, err := identitystore.New(identitystore.Deps{
		DB: handle,
	})
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}

	// Provider table straight from the assembly env-JSON decoder (includes the
	// confidential client's client_secret plus issuer/JWKS).
	providers, _, err := assembly.OAuthProviders(oauthProvidersJSON(t, oauthProviderRow(t, nil)))
	if err != nil {
		t.Fatalf("OAuthProviders: %v", err)
	}
	provider := providers[0]
	if provider.ClientSecret != "oidc-secret-1" {
		t.Fatalf("provider.ClientSecret = %q, want oidc-secret-1", provider.ClientSecret)
	}

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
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
		Policy:           oauthTestPolicy{},
		Audit:            oauthTestAudit{},
		Admin:            st,
		Now:              func() time.Time { return now },
		NewID:            func() (string, error) { nextID++; return fmt.Sprintf("00000000-0000-7000-8000-%012d", nextID), nil },
		Fetch:            fetch,
		Rand:             cryptorand.Reader,
		Providers:        providers,
		Scopes:           []string{"run"},
		GrantKeys:        [][]byte{[]byte("0123456789abcdef0123456789abcdef")},
		RegistrationGate: func(context.Context) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("identity.New on postgres store: %v", err)
	}
	// OAuth is gated on an active administrator; bootstrap one in-process.
	if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
		t.Fatalf("bootstrap admin on postgres: %v", err)
	}

	auth, err := module.BeginOAuth(ctx, identityapi.OAuthBegin{Provider: "oidc", NextPath: "/canvas", AcceptedTerms: true})
	if err != nil {
		t.Fatalf("BeginOAuth on postgres: %v", err)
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
		t.Fatalf("CompleteOAuth on live PostgreSQL failed (C1 regression): %v", err)
	}
	if session.UserID == "" {
		t.Fatalf("session = %+v", session)
	}
	if tokenForm.Get("client_secret") != "oidc-secret-1" {
		t.Fatalf("token request client_secret = %q, want oidc-secret-1 (form=%v)", tokenForm.Get("client_secret"), tokenForm)
	}
	if tokenForm.Get("code_verifier") == "" || tokenForm.Get("code") != "auth-code-1" {
		t.Fatalf("token request form = %v", tokenForm)
	}

	user, err := st.UserByLogin(ctx, "new@example.com")
	if err != nil {
		t.Fatalf("OIDC account not created on postgres: %v", err)
	}
	if user.EmailVerifiedAt.IsZero() {
		t.Fatal("verified OIDC account has no EmailVerifiedAt")
	}
	wantSubject := "https://idp.example.com\x1f" + base64.RawURLEncoding.EncodeToString([]byte("sub-42"))
	binding, found, err := st.FindByProvider(ctx, "oidc", wantSubject)
	if err != nil || !found {
		t.Fatalf("PG normalized binding = %+v found=%v err=%v", binding, found, err)
	}
	if binding.UserID != user.ID || binding.Subject != wantSubject {
		t.Fatalf("binding = %+v, want user %q subject %q", binding, user.ID, wantSubject)
	}
	if strings.ContainsRune(binding.Subject, '\x00') {
		t.Fatalf("stored OIDC subject contains NUL: %q", binding.Subject)
	}
	bindings, err := st.ListByUser(ctx, user.ID)
	if err != nil || len(bindings) != 1 || bindings[0].Subject != wantSubject {
		t.Fatalf("ListByUser on postgres = %+v, %v", bindings, err)
	}

	// The old issuer\x00sub encoding must be refused by PostgreSQL itself
	// (SQLSTATE 22021): this is the C1 failure the SQLite-only tests missed.
	legacy := identityapi.Identity{
		ID: "legacy-nul", UserID: user.ID, Provider: "oidc", Subject: "https://idp.example.com\x00sub-42",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := st.Upsert(ctx, legacy); err == nil {
		t.Fatal("PostgreSQL accepted a NUL subject; the C1 premise no longer holds")
	} else {
		t.Logf("PG_C1_NUL_REJECTED: %v", err)
	}
	t.Logf("PG_OIDC_OK user=%s subject=%q", user.ID, binding.Subject)
}
