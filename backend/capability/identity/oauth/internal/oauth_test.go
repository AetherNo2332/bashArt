package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

func provider() api.OAuthProvider {
	return api.OAuthProvider{
		Name:         "oidc",
		AuthorizeURL: "https://idp.example.com/authorize?audience=bashart",
		TokenURL:     "https://idp.example.com/token",
		UserInfoURL:  "https://idp.example.com/userinfo",
		RedirectURL:  "https://app.example.com/identity/callback",
		ClientID:     "client-1",
		ClientSecret: "secret-1",
		Scopes:       "openid email profile",
	}
}

func TestValidateProvider_RequiresHTTPSAndClientID(t *testing.T) {
	if err := ValidateProvider(provider()); err != nil {
		t.Fatalf("valid provider rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*api.OAuthProvider)
	}{
		{"http_authorize", func(p *api.OAuthProvider) { p.AuthorizeURL = "http://idp.example.com/authorize" }},
		{"http_token", func(p *api.OAuthProvider) { p.TokenURL = "http://idp.example.com/token" }},
		{"relative_user_info", func(p *api.OAuthProvider) { p.UserInfoURL = "/userinfo" }},
		{"no_client_id", func(p *api.OAuthProvider) { p.ClientID = "" }},
		{"credentials_in_url", func(p *api.OAuthProvider) { p.TokenURL = "https://user:pass@idp.example.com/token" }},
		{"unknown_client_auth_method", func(p *api.OAuthProvider) { p.ClientAuthMethod = "private_key_jwt" }},
	}
	for _, tc := range cases {
		p := provider()
		tc.mutate(&p)
		if err := ValidateProvider(p); err == nil {
			t.Fatalf("%s: invalid provider accepted", tc.name)
		}
	}
}

func TestValidateProvider_AcceptsSupportedClientAuthMethods(t *testing.T) {
	for _, method := range []string{"", api.ClientAuthMethodPost, api.ClientAuthMethodBasic} {
		p := provider()
		p.ClientAuthMethod = method
		if err := ValidateProvider(p); err != nil {
			t.Fatalf("client_auth_method %q rejected: %v", method, err)
		}
	}
}

func TestNextPath_RejectsOpenRedirects(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"/canvas", "/canvas", true},
		{"/canvas?x=1", "/canvas?x=1", true},
		{"https://evil.example.com", "", false},
		{"//evil.example.com", "", false},
		{"/ok\r\nSet-Cookie: x=1", "", false},
		{"javascript:alert(1)", "", false},
	}
	for _, tc := range cases {
		got, err := NextPath(tc.in)
		if (err == nil) != tc.ok {
			t.Fatalf("NextPath(%q) err = %v, want ok=%v", tc.in, err, tc.ok)
		}
		if tc.ok && got != tc.want {
			t.Fatalf("NextPath(%q) = %q", tc.in, got)
		}
	}
}

func TestNewState_ProducesPKCES256(t *testing.T) {
	rnd := bytes.NewReader(bytes.Repeat([]byte{3}, 128))
	state, verifier, challenge, err := NewState(rnd)
	if err != nil {
		t.Fatalf("new state: %v", err)
	}
	if state == "" || verifier == "" || challenge == "" {
		t.Fatal("empty state material")
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		t.Fatalf("verifier length = %d", len(verifier))
	}
	if challenge != Challenge(verifier) {
		t.Fatal("challenge is not sha256(verifier)")
	}
	if Hash(state) == state {
		t.Fatal("state hash equals the state")
	}
}

func TestAuthorizeURL_CarriesPKCEAndPreservesProviderQuery(t *testing.T) {
	authURL, err := AuthorizeURL(provider(), "state-1", "challenge-1")
	if err != nil {
		t.Fatalf("authorize url: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	query := parsed.Query()
	if query.Get("code_challenge_method") != "S256" {
		t.Fatalf("challenge method = %q", query.Get("code_challenge_method"))
	}
	if query.Get("code_challenge") != "challenge-1" || query.Get("state") != "state-1" {
		t.Fatalf("query = %v", query)
	}
	if query.Get("audience") != "bashart" {
		t.Fatal("provider query was dropped")
	}
	if query.Get("response_type") != "code" {
		t.Fatal("response_type is not code")
	}
}

type cannedFetcher struct {
	tokenBody   string
	profileBody string
	status      int
}

// fetch is the neutral fake egress: it inspects the request value, not an
// http.Request, so this test needs no transport package at all.
func (c cannedFetcher) fetch(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
	status := c.status
	if status == 0 {
		status = 200
	}
	if strings.HasSuffix(request.URL, "/token") {
		return &outbound.Response{Status: status, Body: []byte(c.tokenBody)}, nil
	}
	return &outbound.Response{Status: status, Body: []byte(c.profileBody)}, nil
}

func TestExchangeCodeAndProfile(t *testing.T) {
	fetcher := cannedFetcher{
		tokenBody:   `{"access_token":"tok","token_type":"Bearer"}`,
		profileBody: `{"sub":"sub-123","email":"Alice@Example.com ","email_verified":true,"preferred_username":"alice","picture":"https://img.example.com/a.png"}`,
	}
	token, err := ExchangeCode(context.Background(), fetcher.fetch, provider(), "code-1", "verifier-1")
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if token != "tok" {
		t.Fatalf("token = %q", token)
	}
	profile, err := FetchProfile(context.Background(), fetcher.fetch, provider(), token)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.Subject != "sub-123" || profile.Email != "alice@example.com" || !profile.EmailVerified {
		t.Fatalf("profile = %+v", profile)
	}
	if profile.Username != "alice" || profile.AvatarURL == "" {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestFetchProfile_UnwrapsDiscourseEnvelope(t *testing.T) {
	fetcher := cannedFetcher{
		profileBody: `{"current_user":{"id":42,"username":"linuxdo_alice","email":"alice@linux.do"}}`,
	}
	profile, err := FetchProfile(context.Background(), fetcher.fetch, provider(), "tok")
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.Subject != "42" || profile.Username != "linuxdo_alice" {
		t.Fatalf("profile = %+v", profile)
	}
	if profile.EmailVerified {
		t.Fatal("missing email_verified must stay false")
	}
}

func TestFetchProfile_RejectsMissingSubject(t *testing.T) {
	fetcher := cannedFetcher{profileBody: `{"email":"a@b.com"}`}
	if _, err := FetchProfile(context.Background(), fetcher.fetch, provider(), "tok"); err == nil {
		t.Fatal("profile without subject accepted")
	}
}

func TestExchangeCode_ClassifiesProviderAnswers(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"refused", 400, `{"error":"invalid_grant"}`},
		{"error_field", 200, `{"error":"invalid_grant"}`},
		{"no_token", 200, `{}`},
		{"upstream_down", 502, `{}`},
	}
	for _, tc := range cases {
		fetcher := cannedFetcher{status: tc.status, tokenBody: tc.body}
		if _, err := ExchangeCode(context.Background(), fetcher.fetch, provider(), "code", "verifier"); err == nil {
			t.Fatalf("%s: exchange accepted", tc.name)
		}
	}
}

// TestExchangeCodeSet_SendsClientSecretOnlyWhenConfigured closes the wire half
// of the OIDC configuration path: a confidential client's client_secret (from
// the assembly provider config) must appear in the token request form, while a
// public PKCE-only client sends no client_secret field at all.
func TestExchangeCodeSet_SendsClientSecretOnlyWhenConfigured(t *testing.T) {
	cases := []struct {
		name   string
		secret string
		want   bool
	}{
		{"confidential_client", "secret-1", true},
		{"public_client", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var form url.Values
			fetch := func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
				if !strings.HasSuffix(request.URL, "/token") {
					return nil, errors.New("unexpected outbound request " + request.URL)
				}
				parsed, err := url.ParseQuery(string(request.Body))
				if err != nil {
					return nil, err
				}
				form = parsed
				return &outbound.Response{Status: 200, Body: []byte(`{"access_token":"tok","id_token":"id-tok"}`)}, nil
			}
			p := provider()
			p.ClientSecret = tc.secret
			set, err := ExchangeCodeSet(context.Background(), fetch, p, "code-1", "verifier-1")
			if err != nil {
				t.Fatalf("exchange: %v", err)
			}
			if set.AccessToken != "tok" || set.IDToken != "id-tok" {
				t.Fatalf("token set = %+v", set)
			}
			got, present := form["client_secret"]
			if present != tc.want {
				t.Fatalf("client_secret present = %v, want %v (form=%v)", present, tc.want, form)
			}
			if tc.want && (len(got) != 1 || got[0] != tc.secret) {
				t.Fatalf("client_secret = %v, want [%s]", got, tc.secret)
			}
			if form.Get("code") != "code-1" || form.Get("code_verifier") != "verifier-1" || form.Get("grant_type") != "authorization_code" {
				t.Fatalf("token form = %v", form)
			}
		})
	}
}

// TestExchangeCodeSet_ClientAuthMethod pins the two client authentication
// methods the admin linuxdo_oauth.client_auth_method can select: post puts the
// secret in the form body (the default), basic puts form-urlencoded
// client_id:client_secret into the Authorization header and keeps the secret
// out of the body. A public client (no secret) sends neither.
func TestExchangeCodeSet_ClientAuthMethod(t *testing.T) {
	cases := []struct {
		name           string
		method         string
		secret         string
		wantFormSecret bool
		wantBasic      bool
	}{
		{name: "default_is_post", method: "", secret: "s3cret value", wantFormSecret: true},
		{name: "explicit_post", method: api.ClientAuthMethodPost, secret: "s3cret value", wantFormSecret: true},
		{name: "basic", method: api.ClientAuthMethodBasic, secret: "s3cret:value", wantBasic: true},
		{name: "basic_public_client", method: api.ClientAuthMethodBasic, secret: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var header map[string]string
			var form url.Values
			fetch := func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
				if !strings.HasSuffix(request.URL, "/token") {
					return nil, errors.New("unexpected outbound request " + request.URL)
				}
				header = request.Header
				parsed, err := url.ParseQuery(string(request.Body))
				if err != nil {
					return nil, err
				}
				form = parsed
				return &outbound.Response{Status: 200, Body: []byte(`{"access_token":"tok"}`)}, nil
			}
			p := provider()
			p.ClientID = "client 1"
			p.ClientSecret = tc.secret
			p.ClientAuthMethod = tc.method
			if _, err := ExchangeCodeSet(context.Background(), fetch, p, "code-1", "verifier-1"); err != nil {
				t.Fatalf("exchange: %v", err)
			}
			gotSecret, present := form["client_secret"]
			if present != tc.wantFormSecret {
				t.Fatalf("client_secret present = %v, want %v (form=%v)", present, tc.wantFormSecret, form)
			}
			if tc.wantFormSecret && (len(gotSecret) != 1 || gotSecret[0] != tc.secret) {
				t.Fatalf("client_secret = %v, want [%s]", gotSecret, tc.secret)
			}
			authorization := header["Authorization"]
			if tc.wantBasic {
				// RFC 6749 §2.3.1: both values are form-urlencoded before base64.
				raw := url.QueryEscape(p.ClientID) + ":" + url.QueryEscape(p.ClientSecret)
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
				if authorization != want {
					t.Fatalf("Authorization = %q, want %q", authorization, want)
				}
			} else if authorization != "" {
				t.Fatalf("Authorization = %q, want none for %s", authorization, tc.name)
			}
			// The method never changes the rest of the token request.
			if form.Get("grant_type") != "authorization_code" || form.Get("code") != "code-1" ||
				form.Get("code_verifier") != "verifier-1" || form.Get("client_id") != p.ClientID {
				t.Fatalf("token form = %v", form)
			}
			if header["Content-Type"] != "application/x-www-form-urlencoded" {
				t.Fatalf("Content-Type = %q", header["Content-Type"])
			}
		})
	}

	p := provider()
	p.ClientAuthMethod = "private_key_jwt"
	if _, err := ExchangeCodeSet(context.Background(), cannedFetcher{}.fetch, p, "code", "verifier"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unsupported client auth method err = %v, want ErrInvalid", err)
	}
}
