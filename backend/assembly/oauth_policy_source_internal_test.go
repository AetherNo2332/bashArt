package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

func staticOAuthProviders() []identityapi.OAuthProvider {
	return []identityapi.OAuthProvider{
		{
			Name: "oidc", AuthorizeURL: "https://idp.example.com/authorize",
			TokenURL: "https://idp.example.com/token", UserInfoURL: "https://idp.example.com/userinfo",
			RedirectURL: "https://app.example.com/cb", ClientID: "oidc-cid", ClientSecret: "oidc-secret",
		},
		{
			Name: "linuxdo", AuthorizeURL: "https://env.linux.do/authorize",
			TokenURL: "https://env.linux.do/token", UserInfoURL: "https://env.linux.do/userinfo",
			RedirectURL: "https://app.example.com/cb", ClientID: "env-linuxdo-cid",
		},
	}
}

// TestOAuthProviderSource_ResolvesLinuxDOFromPolicy pins the composition mapping
// of B6: without a policy row the static table (including an env Linux.do row)
// is used; once the admin saves linuxdo_oauth, that row replaces the static
// Linux.do row on the next resolution, carrying the secret and client auth
// method into identity's provider DTO; a corrupt row fails Linux.do closed
// without taking the other providers down; a store failure surfaces.
func TestOAuthProviderSource_ResolvesLinuxDOFromPolicy(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	policyModule, err := policysettings.New(memory.Deps())
	if err != nil {
		t.Fatalf("new policy module: %v", err)
	}
	static := staticOAuthProviders()
	source := oauthProviderSource(policyModule, static)
	if source == nil {
		t.Fatal("oauthProviderSource returned nil for a wired policy module")
	}

	// No linuxdo_oauth row: the static table passes through unchanged.
	got, err := source(ctx)
	if err != nil {
		t.Fatalf("resolve without policy row: %v", err)
	}
	if len(got) != 2 || got[1].Name != "linuxdo" || got[1].ClientID != "env-linuxdo-cid" {
		t.Fatalf("static table without policy row = %+v", got)
	}

	// Saving the admin row makes the policy the source of truth for Linux.do.
	row := `{"client_auth_method":"client_secret_basic","client_id":"policy-cid",` +
		`"client_secret":"policy-secret","authorization_url":"https://connect.linux.do/oauth2/authorize",` +
		`"token_url":"https://connect.linux.do/oauth2/token","user_info_url":"https://connect.linux.do/session/current.json",` +
		`"redirect_url":"https://app.example.com/identity/oauth/linuxdo/callback","scopes":"read"}`
	if _, err := policyModule.Set(ctx, "admin-1", policysettingsapi.KeyLinuxDOConfig, json.RawMessage(row), 0); err != nil {
		t.Fatalf("save linuxdo policy row: %v", err)
	}
	got, err = source(ctx)
	if err != nil {
		t.Fatalf("resolve with policy row: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("resolved providers = %+v, want oidc + policy linuxdo", got)
	}
	if got[0].Name != "oidc" || got[0].ClientID != "oidc-cid" || got[0].ClientSecret != "oidc-secret" {
		t.Fatalf("static OIDC row changed: %+v", got[0])
	}
	linuxdo := got[1]
	if linuxdo.Name != "linuxdo" || linuxdo.ClientID != "policy-cid" || linuxdo.ClientSecret != "policy-secret" ||
		linuxdo.ClientAuthMethod != "client_secret_basic" || linuxdo.Scopes != "read" ||
		linuxdo.AuthorizeURL != "https://connect.linux.do/oauth2/authorize" ||
		linuxdo.TokenURL != "https://connect.linux.do/oauth2/token" ||
		linuxdo.UserInfoURL != "https://connect.linux.do/session/current.json" ||
		linuxdo.RedirectURL != "https://app.example.com/identity/oauth/linuxdo/callback" {
		t.Fatalf("policy linuxdo provider = %+v", linuxdo)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal providers: %v", err)
	}
	if strings.Contains(string(encoded), "policy-secret") || strings.Contains(string(encoded), "oidc-secret") {
		t.Fatalf("marshalled providers leaked a client secret: %s", encoded)
	}

	// A corrupt row disables Linux.do only; the static OIDC row stays usable.
	memory.Plant(policysettingsapi.KeyLinuxDOConfig, json.RawMessage(`"not-an-object"`))
	got, err = source(ctx)
	if err != nil {
		t.Fatalf("resolve with corrupt policy row: %v", err)
	}
	if len(got) != 1 || got[0].Name != "oidc" {
		t.Fatalf("corrupt policy row must drop only linuxdo, got %+v", got)
	}

	// A store failure is surfaced so the OAuth flow fails closed.
	memory.FailGet = errors.New("settings store down")
	if _, err := source(ctx); err == nil {
		t.Fatal("source hid a store failure")
	}
}
