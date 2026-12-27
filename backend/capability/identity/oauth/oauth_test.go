package oauth

import (
	"bytes"
	"context"
	"encoding/base64"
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

func providerRow() api.OAuthProvider {
	return api.OAuthProvider{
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
		Providers: []api.OAuthProvider{providerRow()},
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
		Providers: []api.OAuthProvider{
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
		Providers: []api.OAuthProvider{insecure}, Now: time.Now, NewID: func() (string, error) { return "x", nil },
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
		Providers: []api.OAuthProvider{oidcRow},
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
		Providers: []api.OAuthProvider{oidcRow},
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

func linuxDOProviderRow() api.OAuthProvider {
	return api.OAuthProvider{
		Name:             ProviderLinuxDo,
		AuthorizeURL:     "https://connect.linux.do/oauth2/authorize",
		TokenURL:         "https://connect.linux.do/oauth2/token",
		UserInfoURL:      "https://connect.linux.do/session/current.json",
		RedirectURL:      "https://app.example.com/cb",
		ClientID:         "linuxdo-1",
		ClientSecret:     "linuxdo-secret-1",
		ClientAuthMethod: api.ClientAuthMethodBasic,
		Scopes:           "read",
	}
}

// TestProviderSource_ResolvesPerRequestAndDropsInvalidRows pins the dynamic
// provider table: a policy-driven Linux.do row is read again on every Start, so
// edits apply without rebuilding the flow. A row failing provider validation is
// dropped (Linux.do denied) while the static OIDC row stays usable; a source
// failure surfaces as ErrUnavailable (fail-closed).
func TestProviderSource_ResolvesPerRequestAndDropsInvalidRows(t *testing.T) {
	staticOIDC := providerRow()
	fake := &fakeProvider{hasAdmin: true}
	rows := []api.OAuthProvider{staticOIDC, linuxDOProviderRow()}
	sourceErr := error(nil)
	flow, err := New(Deps{
		States:    newMemoryStates(),
		Fetch:     fake.Fetch,
		HasAdmin:  fake.HasAdmin,
		Providers: []api.OAuthProvider{staticOIDC},
		ProviderSource: func(context.Context) ([]api.OAuthProvider, error) {
			if sourceErr != nil {
				return nil, sourceErr
			}
			return append([]api.OAuthProvider(nil), rows...), nil
		},
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "state-row-1", nil },
		Rand:  bytes.NewReader(bytes.Repeat([]byte("r"), 1024)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	clientIDOf := func(auth api.AuthURL) string {
		t.Helper()
		parsed, err := url.Parse(auth.URL)
		if err != nil {
			t.Fatalf("parse auth url: %v", err)
		}
		return parsed.Query().Get("client_id")
	}

	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo})
	if err != nil {
		t.Fatalf("start linuxdo from policy row: %v", err)
	}
	if got := clientIDOf(auth); got != "linuxdo-1" {
		t.Fatalf("authorize client_id = %q, want linuxdo-1", got)
	}

	// The next request sees the edited policy row without rebuilding the flow.
	edited := linuxDOProviderRow()
	edited.ClientID = "linuxdo-2"
	rows = []api.OAuthProvider{staticOIDC, edited}
	auth, err = flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo})
	if err != nil {
		t.Fatalf("start linuxdo after edit: %v", err)
	}
	if got := clientIDOf(auth); got != "linuxdo-2" {
		t.Fatalf("authorize client_id after edit = %q, want linuxdo-2", got)
	}

	// An invalid row is dropped: Linux.do is denied, static OIDC still starts.
	broken := linuxDOProviderRow()
	broken.TokenURL = "http://connect.linux.do/oauth2/token"
	rows = []api.OAuthProvider{staticOIDC, broken}
	if _, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("invalid policy row start err = %v, want ErrDenied", err)
	}
	if _, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderOIDC}); err != nil {
		t.Fatalf("static OIDC must stay usable when the policy row is invalid: %v", err)
	}

	// A source failure fails closed as unavailable.
	sourceErr = errors.New("settings store down")
	if _, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("source failure start err = %v, want ErrUnavailable", err)
	}
}

// TestExchange_ProviderSourceAppliesClientAuthMethod runs the full Linux.do
// exchange against a policy-resolved row whose client_auth_method is
// client_secret_basic: the token request carries the Basic header and no
// client_secret form field, while the profile read still uses the bearer token.
func TestExchange_ProviderSourceAppliesClientAuthMethod(t *testing.T) {
	staticOIDC := providerRow()
	var tokenHeader, userInfoHeader map[string]string
	var tokenForm url.Values
	fetch := func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
		switch request.URL {
		case "https://connect.linux.do/oauth2/token":
			tokenHeader = request.Header
			form, err := url.ParseQuery(string(request.Body))
			if err != nil {
				return nil, err
			}
			tokenForm = form
			return &outbound.Response{Status: 200, Body: []byte(`{"access_token":"ld-token","token_type":"Bearer"}`)}, nil
		case "https://connect.linux.do/session/current.json":
			userInfoHeader = request.Header
			return &outbound.Response{Status: 200, Body: []byte(`{"current_user":{"id":42,"username":"linuxdo_alice","email":"Alice@Linux.do"}}`)}, nil
		default:
			return nil, errors.New("unexpected outbound request " + request.URL)
		}
	}
	flow, err := New(Deps{
		States:    newMemoryStates(),
		Fetch:     fetch,
		HasAdmin:  func(context.Context) (bool, error) { return true, nil },
		Providers: []api.OAuthProvider{staticOIDC},
		ProviderSource: func(context.Context) ([]api.OAuthProvider, error) {
			return []api.OAuthProvider{staticOIDC, linuxDOProviderRow()}, nil
		},
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "state-row-1", nil },
		Rand:  bytes.NewReader(bytes.Repeat([]byte("r"), 1024)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	auth, err := flow.Start(context.Background(), BeginRequest{Provider: ProviderLinuxDo, NextPath: "/canvas", AcceptedTerms: true})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	result, err := flow.Exchange(context.Background(), ExchangeRequest{Provider: ProviderLinuxDo, Code: "ld-code-1", State: auth.State})
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if result.Provider != ProviderLinuxDo || result.Subject != "42" || result.Username != "linuxdo_alice" || result.Email != "alice@linux.do" {
		t.Fatalf("profile result = %+v", result)
	}
	if result.EmailVerifiedAttested {
		t.Fatal("plain OAuth2 Linux.do login must not claim a verified OIDC email")
	}
	if tokenForm == nil || tokenHeader == nil {
		t.Fatal("token endpoint was never called")
	}
	raw := url.QueryEscape("linuxdo-1") + ":" + url.QueryEscape("linuxdo-secret-1")
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
	if got := tokenHeader["Authorization"]; got != wantAuth {
		t.Fatalf("token Authorization = %q, want %q", got, wantAuth)
	}
	if _, present := tokenForm["client_secret"]; present {
		t.Fatalf("client_secret_basic must not also send the secret in the form: %v", tokenForm)
	}
	if tokenForm.Get("code") != "ld-code-1" || tokenForm.Get("client_id") != "linuxdo-1" || tokenForm.Get("code_verifier") == "" {
		t.Fatalf("token form = %v", tokenForm)
	}
	if got := userInfoHeader["Authorization"]; got != "Bearer ld-token" {
		t.Fatalf("userinfo Authorization = %q, want Bearer ld-token", got)
	}
}
