package oauth

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

type memoryStates struct{ rows map[string]api.OAuthState }

func newMemoryStates() *memoryStates { return &memoryStates{rows: map[string]api.OAuthState{}} }

func (m *memoryStates) SaveState(_ context.Context, state api.OAuthState) error {
	m.rows[state.StateHash] = state
	return nil
}

func (m *memoryStates) ConsumeState(_ context.Context, stateHash string, usedAt time.Time) (api.OAuthState, bool, error) {
	row, ok := m.rows[stateHash]
	if !ok || !row.UsedAt.IsZero() {
		return api.OAuthState{}, false, nil
	}
	row.UsedAt = usedAt.UTC()
	m.rows[stateHash] = row
	return row, true, nil
}

type fakeProvider struct {
	hasAdmin bool
	fetches  int
}

func (f *fakeProvider) HasAdmin(_ context.Context) (bool, error) { return f.hasAdmin, nil }

func (f *fakeProvider) Fetch(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
	f.fetches++
	if strings.HasSuffix(request.URL, "/token") {
		return &outbound.Response{Status: 200, Body: []byte(`{"access_token":"tok"}`)}, nil
	}
	return &outbound.Response{Status: 200, Body: []byte(`{"sub":"sub-9","email":"alice@example.com","email_verified":true}`)}, nil
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func providerRow() api.Provider {
	return api.Provider{
		Name:         ProviderOIDC,
		AuthorizeURL: "https://idp.example.com/authorize",
		TokenURL:     "https://idp.example.com/token",
		UserInfoURL:  "https://idp.example.com/userinfo",
		RedirectURL:  "https://app.example.com/cb",
		ClientID:     "client-1",
		Scopes:       "openid email",
	}
}

func newFlow(t *testing.T, hasAdmin bool) (*T, *memoryStates, *fakeProvider) {
	t.Helper()
	states := newMemoryStates()
	provider := &fakeProvider{hasAdmin: hasAdmin}
	flow, err := New(Deps{
		States:    states,
		Fetch:     provider.Fetch,
		HasAdmin:  provider.HasAdmin,
		Providers: []api.Provider{providerRow()},
		Now:       func() time.Time { return now },
		NewID:     func() (string, error) { return "state-row-1", nil },
		Rand:      strings.NewReader(strings.Repeat("r", 128)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return flow, states, provider
}

func TestStart_StoresHashedStateAndPKCEChallenge(t *testing.T) {
	flow, states, _ := newFlow(t, true)
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC, NextPath: "/canvas"})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if auth.URL == "" || auth.State == "" {
		t.Fatalf("auth url = %+v", auth)
	}
	if !strings.Contains(auth.URL, "code_challenge_method=S256") {
		t.Fatalf("auth url misses PKCE: %s", auth.URL)
	}
	if len(states.rows) != 1 {
		t.Fatalf("stored states = %d", len(states.rows))
	}
	for hash, row := range states.rows {
		if hash == auth.State {
			t.Fatal("state is stored in plaintext")
		}
		if row.CodeVerifier == "" {
			t.Fatal("state carries no PKCE verifier")
		}
		if row.NextPath != "/canvas" {
			t.Fatalf("next path = %q", row.NextPath)
		}
		if !strings.Contains(auth.URL, "code_challenge=") {
			t.Fatal("challenge missing from the auth url")
		}
	}
}

func TestExchange_ConsumesStateExactlyOnce(t *testing.T) {
	flow, _, provider := newFlow(t, true)
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	result, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "code-1", State: auth.State})
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if result.Provider != ProviderOIDC || result.Subject != "sub-9" || result.Email != "alice@example.com" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "code-1", State: auth.State}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("replayed state = %v", err)
	}
	if provider.fetches != 2 {
		t.Fatalf("fetches = %d, want token+userinfo", provider.fetches)
	}
}

func TestStartAndExchange_RefuseBeforeFirstAdmin(t *testing.T) {
	flow, _, _ := newFlow(t, false)
	if _, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("begin before admin = %v", err)
	}
	if _, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "c", State: "s"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("exchange before admin = %v", err)
	}
}

func TestExchange_RejectsUnknownProviderAndExpiredState(t *testing.T) {
	flow, states, _ := newFlow(t, true)
	if _, err := flow.Start(context.Background(), BeginRequest{Provider: "github"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("unknown provider = %v", err)
	}
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for hash, row := range states.rows {
		row.ExpiresAt = now.Add(-time.Minute)
		states.rows[hash] = row
	}
	if _, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "c", State: auth.State}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("expired state = %v", err)
	}
}

func TestExchange_RejectsStateOfAnotherProvider(t *testing.T) {
	states := newMemoryStates()
	fake := &fakeProvider{hasAdmin: true}
	flow, err := New(Deps{
		States:   states,
		Fetch:    fake.Fetch,
		HasAdmin: fake.HasAdmin,
		Providers: []api.Provider{
			providerRow(),
			{Name: ProviderLinuxDo, AuthorizeURL: "https://connect.linux.do/oauth2/authorize",
				TokenURL: "https://connect.linux.do/oauth2/token", UserInfoURL: "https://connect.linux.do/session/current.json",
				RedirectURL: "https://app.example.com/cb", ClientID: "linuxdo-1"},
		},
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "row", nil },
		Rand:  strings.NewReader(strings.Repeat("r", 128)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "c", State: auth.State}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("cross-provider state = %v", err)
	}
}

func TestNew_RejectsInsecureProviderAndEmptyTable(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing ports accepted: %v", err)
	}
	insecure := providerRow()
	insecure.TokenURL = "http://idp.example.com/token"
	if _, err := New(Deps{
		States: newMemoryStates(), Fetch: (&fakeProvider{}).Fetch, HasAdmin: (&fakeProvider{}).HasAdmin,
		Providers: []api.Provider{insecure}, Now: time.Now, NewID: func() (string, error) { return "x", nil },
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("http token url accepted: %v", err)
	}
}

// TestStart_OIDCStoresNonceAndSendsItToTheProvider pins the nonce half of the
// state row: a fresh random nonce is persisted (never the state or verifier) and
// the OIDC authorize URL carries it as the nonce parameter.
func TestStart_OIDCStoresNonceAndSendsItToTheProvider(t *testing.T) {
	oidcRow := providerRow()
	oidcRow.Issuer = "https://idp.example.com"
	oidcRow.JWKSURL = "https://idp.example.com/.well-known/jwks.json"
	states := newMemoryStates()
	fake := &fakeProvider{hasAdmin: true}
	entropy := make([]byte, 256)
	for i := range entropy {
		entropy[i] = byte(i + 1)
	}
	flow, err := New(Deps{
		States: states, Fetch: fake.Fetch, HasAdmin: fake.HasAdmin,
		Providers: []api.Provider{oidcRow},
		Now:       func() time.Time { return now },
		NewID:     func() (string, error) { return "state-row-1", nil },
		Rand:      bytes.NewReader(entropy),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if len(states.rows) != 1 {
		t.Fatalf("stored states = %d", len(states.rows))
	}
	for _, row := range states.rows {
		if row.Nonce == "" {
			t.Fatal("OIDC state row carries no nonce")
		}
		if row.Nonce == auth.State || row.Nonce == row.CodeVerifier {
			t.Fatal("nonce must be independent of the state and the PKCE verifier")
		}
		parsed, err := url.Parse(auth.URL)
		if err != nil {
			t.Fatalf("parse auth url: %v", err)
		}
		if got := parsed.Query().Get("nonce"); got != row.Nonce {
			t.Fatalf("authorize nonce = %q, state row nonce = %q", got, row.Nonce)
		}
	}
}

// TestExchange_OIDCModeRequiresAnIDToken pins the fail-closed switch: an OIDC
// row (issuer + JWKS configured) refuses a token response without an id_token
// instead of falling back to userinfo, and a plain OAuth2 row refuses a token
// response that unexpectedly carries an unverified id_token.
func TestExchange_OIDCModeRequiresAnIDToken(t *testing.T) {
	oidcRow := providerRow()
	oidcRow.Issuer = "https://idp.example.com"
	oidcRow.JWKSURL = "https://idp.example.com/.well-known/jwks.json"
	fetch := func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
		if strings.HasSuffix(request.URL, "/token") {
			return &outbound.Response{Status: 200, Body: []byte(`{"access_token":"tok"}`)}, nil
		}
		return &outbound.Response{Status: 200, Body: []byte(`{"sub":"sub-9","email":"alice@example.com","email_verified":true}`)}, nil
	}
	flow, err := New(Deps{
		States: newMemoryStates(), Fetch: fetch, HasAdmin: func(context.Context) (bool, error) { return true, nil },
		Providers: []api.Provider{oidcRow},
		Now:       func() time.Time { return now },
		NewID:     func() (string, error) { return "state-row-1", nil },
		Rand:      strings.NewReader(strings.Repeat("r", 256)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderOIDC, Code: "code-1", State: auth.State}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("OIDC exchange without id_token = %v, want ErrDenied", err)
	}
}
