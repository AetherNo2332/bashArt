package identity

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/api/contracttest"
)

// failingCountDirectory keeps the real directory for every read except
// UserCount, so one persistence failure can be injected without faking the rest
// of the capability. It names no api/deps.go type (G3).
type failingCountDirectory struct {
	inner *memoryBackend
}

func (d failingCountDirectory) UserByID(ctx context.Context, userID string) (api.User, error) {
	return d.inner.UserByID(ctx, userID)
}

func (d failingCountDirectory) UserByLogin(ctx context.Context, login string) (api.User, error) {
	return d.inner.UserByLogin(ctx, login)
}

func (d failingCountDirectory) HasAdmin(ctx context.Context) (bool, error) {
	return d.inner.HasAdmin(ctx)
}

func (d failingCountDirectory) UserCount(context.Context) (int, error) {
	return 0, errors.New("directory read failed")
}

func (d failingCountDirectory) CountActiveAdminsExcluding(_ context.Context, excludeID string) (int, error) {
	return d.inner.CountActiveAdminsExcluding(context.Background(), excludeID)
}

func (d failingCountDirectory) CountUsersByGroupCode(_ context.Context, code string) (int, error) {
	return d.inner.CountUsersByGroupCode(context.Background(), code)
}

func newSettingsModule(t *testing.T, mutate func(*contracttest.Deps)) (*Module, *memoryBackend) {
	t.Helper()
	backend := newBackend()
	deps := backend.deps()
	if mutate != nil {
		mutate(&deps)
	}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return module, backend
}

func TestPublicSettings_ReflectsFirstUserAndGate(t *testing.T) {
	ctx := context.Background()

	// No accounts and no gate wired: bootstrap registration is the only open
	// path, and the snapshot says so. The policy source carries the registration
	// facts; identity projects them rather than hardcoding any.
	policy := api.RegistrationPolicy{
		RequireEmail:        true,
		RequireVerification: true,
		LoginMode:           "modal",
		AgreementTitle:      "Terms",
		AgreementContent:    "Terms body",
		LinuxDOEnabled:      true,
	}
	module, _ := newSettingsModule(t, func(deps *contracttest.Deps) {
		deps.Policy = staticPolicy{policy: policy}
	})
	settings, err := module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings: %v", err)
	}
	if !settings.Available || !settings.FirstUser || !settings.AllowRegister {
		t.Fatalf("bootstrap snapshot = %+v", settings)
	}
	if !settings.RequireEmailOnRegister || !settings.RequireVerificationOnRegister ||
		!settings.EmailRecoveryEnabled {
		t.Fatalf("capability facts not projected: %+v", settings)
	}
	if len(settings.LoginMethods) != 1 || settings.LoginMethods[0] != "password" {
		t.Fatalf("login methods = %v, want [password]", settings.LoginMethods)
	}
	if settings.LoginMode != "modal" || settings.AgreementTitle != "Terms" ||
		settings.AgreementContent != "Terms body" || !settings.LinuxDOEnabled {
		t.Fatalf("policy facts not projected: %+v", settings)
	}

	// Once an account exists the nil gate fails closed.
	if _, err := module.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	settings, err = module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings after seed: %v", err)
	}
	if settings.FirstUser || settings.AllowRegister {
		t.Fatalf("post-bootstrap snapshot = %+v, want both false", settings)
	}

	// An open gate reopens registration; a failing gate stays closed and must
	// not fail the public endpoint itself.
	open, _ := newSettingsModule(t, func(deps *contracttest.Deps) {
		deps.RegistrationGate = func(context.Context) (bool, error) { return true, nil }
	})
	if _, err := open.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	openSettings, err := open.PublicSettings(ctx)
	if err != nil || !openSettings.AllowRegister {
		t.Fatalf("open gate = %+v, %v", openSettings, err)
	}

	failing, _ := newSettingsModule(t, func(deps *contracttest.Deps) {
		deps.RegistrationGate = func(context.Context) (bool, error) {
			return true, errors.New("policy source unavailable")
		}
	})
	if _, err := failing.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	failingSettings, err := failing.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("failing gate must be fail-closed, not an endpoint error: %v", err)
	}
	if failingSettings.AllowRegister {
		t.Fatal("failing gate reported registration open")
	}
}

func TestPublicSettings_DerivesFederatedChoicesFromProviders(t *testing.T) {
	oidc := testProvider()
	oidc.Name = "corp-oidc"
	oidc.Issuer = "https://idp.example.com"
	oidc.JWKSURL = "https://idp.example.com/jwks"

	linuxdo := testProvider()
	linuxdo.Name = "linuxdo"

	module, _ := newSettingsModule(t, func(deps *contracttest.Deps) {
		deps.Providers = []api.OAuthProvider{oidc, linuxdo}
		deps.Policy = staticPolicy{policy: api.RegistrationPolicy{LinuxDOEnabled: true}}
	})
	settings, err := module.PublicSettings(context.Background())
	if err != nil {
		t.Fatalf("public settings: %v", err)
	}
	if len(settings.OIDCProviders) != 1 {
		t.Fatalf("oidc providers = %+v, want 1", settings.OIDCProviders)
	}
	if settings.OIDCProviders[0].ID != "corp-oidc" || settings.OIDCProviders[0].Label != "corp-oidc" {
		t.Fatalf("oidc provider = %+v", settings.OIDCProviders[0])
	}
	if !settings.LinuxDOEnabled {
		t.Fatal("linux_do_enabled = false when the policy source enables it")
	}

	// An OIDC-only table with a zero policy must not advertise Linux.do.
	oidcOnly, _ := newSettingsModule(t, func(deps *contracttest.Deps) {
		deps.Providers = []api.OAuthProvider{oidc}
	})
	oidcSettings, err := oidcOnly.PublicSettings(context.Background())
	if err != nil {
		t.Fatalf("oidc-only settings: %v", err)
	}
	if oidcSettings.LinuxDOEnabled || len(oidcSettings.OIDCProviders) != 1 {
		t.Fatalf("oidc-only snapshot = %+v", oidcSettings)
	}
}

// TestPublicSettings_DefaultsKeepVerificationOff pins the default-off posture:
// the zero policy (policysettings seed default) projects email/verification as
// optional, login_methods stays password-only, and after the first account a
// missing gate reports registration closed.
func TestPublicSettings_DefaultsKeepVerificationOff(t *testing.T) {
	ctx := context.Background()
	module, _ := newSettingsModule(t, nil)

	settings, err := module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings before bootstrap: %v", err)
	}
	if !settings.FirstUser || !settings.AllowRegister {
		t.Fatalf("bootstrap snapshot = %+v, want first_user and allow_register", settings)
	}
	if settings.RequireEmailOnRegister || settings.RequireVerificationOnRegister {
		t.Fatalf("default verification switches on: %+v", settings)
	}
	if len(settings.LoginMethods) != 1 || settings.LoginMethods[0] != "password" {
		t.Fatalf("default login methods = %v, want [password]", settings.LoginMethods)
	}

	if _, err := module.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	settings, err = module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings after bootstrap: %v", err)
	}
	if settings.FirstUser || settings.AllowRegister {
		t.Fatalf("post-bootstrap default snapshot = %+v, want registration closed", settings)
	}
	if settings.RequireEmailOnRegister || settings.RequireVerificationOnRegister {
		t.Fatalf("post-bootstrap verification switches on: %+v", settings)
	}
	if len(settings.LoginMethods) != 1 || settings.LoginMethods[0] != "password" {
		t.Fatalf("post-bootstrap login methods = %v, want [password]", settings.LoginMethods)
	}
}

// staticPolicy is the test policy source returning a fixed registration policy.
type staticPolicy struct {
	policy api.RegistrationPolicy
}

func (s staticPolicy) RegistrationPolicy(context.Context) (api.RegistrationPolicy, error) {
	return s.policy, nil
}

func TestPublicSettings_DirectoryFailureIsUnavailable(t *testing.T) {
	backend := newBackend()
	deps := backend.deps()
	deps.Directory = failingCountDirectory{inner: backend}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if _, err := module.PublicSettings(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
