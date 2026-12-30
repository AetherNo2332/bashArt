package internal

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

// TestExtractProfile_ConfiguredPathsResolveDotNesting pins ruling S1: each
// configured claim path walks a nested JSON object by dot-separated segments,
// and the five fields resolve against those paths before the static fallbacks.
func TestExtractProfile_ConfiguredPathsResolveDotNesting(t *testing.T) {
	provider := api.OAuthProvider{
		SubjectField:     "profile.uid",
		UsernameField:    "profile.login",
		DisplayNameField: "profile.display.name",
		EmailField:      "profile.mail",
		AvatarField:      "profile.avatar.url",
	}
	claims := map[string]any{
		"profile": map[string]any{
			"uid":   "sub-nested-7",
			"login": "nest_alice",
			"mail":  "NEST@Example.com ",
			"display": map[string]any{
				"name": "Nested Alice",
			},
			"avatar": map[string]any{
				"url": "https://img.example.com/n.png",
			},
		},
	}
	profile := extractProfile(provider, claims)
	if profile.Subject != "sub-nested-7" || profile.Username != "nest_alice" ||
		profile.DisplayName != "Nested Alice" || profile.Email != "nest@example.com" ||
		profile.AvatarURL != "https://img.example.com/n.png" {
		t.Fatalf("nested profile = %+v", profile)
	}
}

// TestExtractProfile_StaticFallbackChains covers the default claim keys used
// when the provider path is empty, in the documented order.
func TestExtractProfile_StaticFallbackChains(t *testing.T) {
	cases := []struct {
		name    string
		claims  map[string]any
		subject string
		username string
		display string
		email   string
		avatar  string
	}{
		{
			name: "subject_id",
			claims: map[string]any{
				"id": 42, "username": "alice", "name": "Alice",
				"email": "alice@example.com", "picture": "https://img.example.com/p.png",
			},
			subject: "42", username: "alice", display: "Alice",
			email: "alice@example.com", avatar: "https://img.example.com/p.png",
		},
		{
			name: "username_name_display_name",
			claims: map[string]any{
				"sub": "sub-9", "name": "Only Name",
				"display_name": "Display Only", "avatar_url": "https://img.example.com/a.png",
			},
			subject: "sub-9", username: "Only Name", display: "Display Only",
			avatar: "https://img.example.com/a.png",
		},
		{
			name: "preferred_username_wins",
			claims: map[string]any{
				"sub": "sub-10", "preferred_username": "pref_alice", "username": "raw_alice",
				"picture": "https://img.example.com/b.png",
			},
			subject: "sub-10", username: "pref_alice", avatar: "https://img.example.com/b.png",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			profile := extractProfile(api.OAuthProvider{}, tc.claims)
			if profile.Subject != tc.subject || profile.Username != tc.username ||
				profile.DisplayName != tc.display || profile.Email != tc.email ||
				profile.AvatarURL != tc.avatar {
				t.Fatalf("profile = %+v", profile)
			}
		})
	}
}

// TestFetchProfile_CustomClaimPaths drives the HTTP path: a provider row with
// configured paths reads the nested fields out of the userinfo answer.
func TestFetchProfile_CustomClaimPaths(t *testing.T) {
	fetcher := cannedFetcher{profileBody: `{
		"profile": {"uid": "sub-nested", "login": "nest_bob",
			"display": {"name": "Nested Bob"}, "mail": "Bob@Example.com",
			"avatar": {"url": "https://img.example.com/bob.png"}}}
	}`}
	p := provider()
	p.SubjectField = "profile.uid"
	p.UsernameField = "profile.login"
	p.DisplayNameField = "profile.display.name"
	p.EmailField = "profile.mail"
	p.AvatarField = "profile.avatar.url"
	profile, err := FetchProfile(context.Background(), fetcher.fetch, p, "tok")
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.Subject != "sub-nested" || profile.Username != "nest_bob" ||
		profile.DisplayName != "Nested Bob" || profile.Email != "bob@example.com" ||
		profile.AvatarURL != "https://img.example.com/bob.png" {
		t.Fatalf("profile = %+v", profile)
	}
}

// TestValidateProvider_LoopbackRedirectExempt pins ruling S3: only the redirect
// callback may stay on plain HTTP, and only for a loopback host; the authorize,
// token and user_info endpoints still force HTTPS.
func TestValidateProvider_LoopbackRedirectExempt(t *testing.T) {
	allowed := []string{
		"http://127.0.0.1:8080/callback",
		"http://localhost:8080/callback",
		"http://[::1]:8080/callback",
	}
	for _, redirect := range allowed {
		p := provider()
		p.RedirectURL = redirect
		if err := ValidateProvider(p); err != nil {
			t.Fatalf("loopback redirect %q rejected: %v", redirect, err)
		}
	}

	rejected := []struct {
		label string
		mutate func(*api.OAuthProvider)
	}{
		{"redirect_non_loopback_http", func(p *api.OAuthProvider) { p.RedirectURL = "http://app.example.com/callback" }},
		{"authorize_loopback_http", func(p *api.OAuthProvider) { p.AuthorizeURL = "http://127.0.0.1:8080/authorize" }},
		{"token_loopback_http", func(p *api.OAuthProvider) { p.TokenURL = "http://localhost:8080/token" }},
		{"userinfo_loopback_http", func(p *api.OAuthProvider) { p.UserInfoURL = "http://[::1]:8080/userinfo" }},
	}
	for _, tc := range rejected {
		p := provider()
		tc.mutate(&p)
		if err := ValidateProvider(p); err == nil {
			t.Fatalf("%s: invalid provider accepted", tc.label)
		}
	}
}

// TestNormalizeScopes pins ruling S7: split on spaces and commas, trim, drop
// empty, dedupe keeping the first occurrence, join with a single space.
func TestNormalizeScopes(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"openid email profile", "openid email profile"},
		{"openid,email,openid,profile", "openid email profile"},
		{"  openid ,  email  ,openid ", "openid email"},
		{"a,b, a", "a b"},
		{"", ""},
		{"   ", ""},
		{",,,", ""},
		{"email\topenid\nprofile", "email openid profile"},
	}
	for _, tc := range cases {
		if got := NormalizeScopes(tc.in); got != tc.want {
			t.Fatalf("NormalizeScopes(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestNormalizeProviders_NormalizesScopes drives the config read/write path:
// the scope list is normalized when the provider table is normalized.
func TestNormalizeProviders_NormalizesScopes(t *testing.T) {
	rows := NormalizeProviders([]api.OAuthProvider{{
		Name: "oidc", Scopes: " openid,email, openid ",
	}})
	if len(rows) != 1 || rows[0].Scopes != "openid email" {
		t.Fatalf("scopes = %q", rows[0].Scopes)
	}
}

// TestVerifyIDToken_CustomClaimPaths reads the profile fields out of a verified
// id_token through the configured nested paths.
func TestVerifyIDToken_CustomClaimPaths(t *testing.T) {
	key := newRSASigningKey(t, "k1")
	claims := map[string]any{
		"iss": "https://idp.example.com", "sub": "sub-42", "aud": "client-1",
		"nonce": "nonce-1", "iat": oidcNow.Unix(), "exp": oidcNow.Add(5 * time.Minute).Unix(),
		"profile": map[string]any{
			"login": "oidc_bob", "display": map[string]any{"name": "OIDC Bob"},
			"avatar": map[string]any{"url": "https://img.example.com/oidc.png"},
		},
	}
	p := oidcProvider()
	p.UsernameField = "profile.login"
	p.DisplayNameField = "profile.display.name"
	p.AvatarField = "profile.avatar.url"
	verified, err := VerifyIDToken(context.Background(), jwksFetcher(rsaJWKS(t, key)),
		p, key.sign(t, claims), "nonce-1", oidcNow)
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if verified.Username != "oidc_bob" || verified.DisplayName != "OIDC Bob" ||
		verified.AvatarURL != "https://img.example.com/oidc.png" {
		t.Fatalf("verified claims = %+v", verified)
	}
}
