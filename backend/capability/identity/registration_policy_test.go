package identity

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
)

// these tests pin the effective registration policy: the injected policy source
// governs both admission and the public settings projection, for the
// first-account bootstrap as well as every later registration. The policy
// matrix is RequireEmail × RequireVerification, with RequireVerification
// implying RequireEmail (the verify_email code is bound to the address).

func TestRegister_RelaxedPolicyAllowsPasswordOnly(t *testing.T) {
	ctx := context.Background()
	enabled := true
	// The zero policy matches the relaxed policysettings seed defaults.
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{})

	settings, err := module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings before bootstrap: %v", err)
	}
	if !settings.FirstUser || !settings.AllowRegister {
		t.Fatalf("bootstrap settings = %+v, want first_user and allow_register", settings)
	}
	if settings.RequireEmailOnRegister || settings.RequireVerificationOnRegister {
		t.Fatalf("relaxed settings = %+v, want email and verification both optional", settings)
	}

	// The first account bootstraps the administrator without an email or code.
	admin, err := module.RegisterVerified(ctx, "root", "", "root-password-1", "Root", "", true)
	if err != nil {
		t.Fatalf("password-only bootstrap: %v", err)
	}
	adminRow := backend.users[admin.UserID]
	if adminRow.Role != "admin" || adminRow.Email != "" || !adminRow.EmailVerifiedAt.IsZero() {
		t.Fatalf("bootstrap row = role %q email %q verified %s", adminRow.Role, adminRow.Email, adminRow.EmailVerifiedAt)
	}

	// A second addressless account also succeeds (users.email allows repeated
	// empty strings through the partial unique index).
	alice, err := module.RegisterVerified(ctx, "alice", "", "alice-password-1", "Alice", "", true)
	if err != nil {
		t.Fatalf("password-only second account: %v", err)
	}
	aliceRow := backend.users[alice.UserID]
	if aliceRow.Role != "user" || aliceRow.Email != "" || !aliceRow.EmailVerifiedAt.IsZero() {
		t.Fatalf("second row = role %q email %q verified %s", aliceRow.Role, aliceRow.Email, aliceRow.EmailVerifiedAt)
	}

	// Terms remain mandatory regardless of policy.
	if _, err := module.RegisterVerified(ctx, "bob", "", "bob-password-1", "", "", false); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("register without accepted terms = %v, want ErrInvalid", err)
	}

	// After bootstrap the settings keep projecting the same effective policy.
	settings, err = module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings after bootstrap: %v", err)
	}
	if settings.FirstUser || !settings.AllowRegister ||
		settings.RequireEmailOnRegister || settings.RequireVerificationOnRegister {
		t.Fatalf("post-bootstrap settings = %+v", settings)
	}
}

func TestRegister_RequireEmailWithoutVerification(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{RequireEmail: true})

	settings, err := module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings: %v", err)
	}
	if !settings.RequireEmailOnRegister || settings.RequireVerificationOnRegister {
		t.Fatalf("settings = %+v, want email required and verification optional", settings)
	}

	// Missing email is refused before any account exists (bootstrap included).
	if _, err := module.RegisterVerified(ctx, "root", "", "root-password-1", "Root", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bootstrap without email = %v, want ErrInvalid", err)
	}
	if userCount(backend) != 0 {
		t.Fatal("a refused bootstrap created an account")
	}

	// Bootstrap with an email and no code: admin, unverified.
	admin, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true)
	if err != nil {
		t.Fatalf("bootstrap with email only: %v", err)
	}
	adminRow := backend.users[admin.UserID]
	if adminRow.Role != "admin" || adminRow.Email != "root@example.com" || !adminRow.EmailVerifiedAt.IsZero() {
		t.Fatalf("bootstrap row = role %q email %q verified %s", adminRow.Role, adminRow.Email, adminRow.EmailVerifiedAt)
	}

	// Later accounts need the address but not a code.
	if _, err := module.RegisterVerified(ctx, "alice", "", "alice-password-1", "Alice", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("second account without email = %v, want ErrInvalid", err)
	}
	alice, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "", true)
	if err != nil {
		t.Fatalf("second account with email only: %v", err)
	}
	aliceRow := backend.users[alice.UserID]
	if aliceRow.Role != "user" || aliceRow.Email != "alice@example.com" || !aliceRow.EmailVerifiedAt.IsZero() {
		t.Fatalf("second row = role %q email %q verified %s", aliceRow.Role, aliceRow.Email, aliceRow.EmailVerifiedAt)
	}
}

func TestRegister_RequireVerificationImpliesEmail(t *testing.T) {
	ctx := context.Background()
	enabled := true
	// RequireEmail is false, but RequireVerification implies it.
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{RequireVerification: true})

	settings, err := module.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("public settings: %v", err)
	}
	if !settings.RequireEmailOnRegister || !settings.RequireVerificationOnRegister {
		t.Fatalf("settings = %+v, want both projected true", settings)
	}

	// First account: no email is refused, and an email without a code is refused.
	if _, err := module.RegisterVerified(ctx, "root", "", "root-password-1", "Root", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bootstrap without email = %v, want ErrInvalid", err)
	}
	if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bootstrap without code = %v, want ErrInvalid", err)
	}
	if userCount(backend) != 0 {
		t.Fatal("a refused bootstrap created an account")
	}

	// The bootstrap can request its verify_email code and register with it.
	if _, err := module.RequestCode(ctx, "root@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request bootstrap code: %v", err)
	}
	rootCode := codeFor(t, backend, "root@example.com", "verify_email")
	if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", flipCode(rootCode), true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bootstrap with wrong code = %v, want ErrInvalid", err)
	}
	if userCount(backend) != 0 {
		t.Fatal("a wrong bootstrap code created an account")
	}
	admin, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", rootCode, true)
	if err != nil {
		t.Fatalf("bootstrap with code: %v", err)
	}
	adminRow := backend.users[admin.UserID]
	if adminRow.Role != "admin" || adminRow.EmailVerifiedAt.IsZero() {
		t.Fatalf("bootstrap row = role %q verified %s", adminRow.Role, adminRow.EmailVerifiedAt)
	}

	// Second account: code mandatory, wrong code refused, right code verifies.
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request alice code: %v", err)
	}
	aliceCode := codeFor(t, backend, "alice@example.com", "verify_email")
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("second account without code = %v, want ErrInvalid", err)
	}
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", flipCode(aliceCode), true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("second account with wrong code = %v, want ErrInvalid", err)
	}
	alice, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", aliceCode, true)
	if err != nil {
		t.Fatalf("second account with code: %v", err)
	}
	if backend.users[alice.UserID].EmailVerifiedAt.IsZero() {
		t.Fatal("verified account has zero EmailVerifiedAt")
	}

	// A consumed code cannot be replayed.
	if _, err := module.RegisterVerified(ctx, "alice2", "alice@example.com", "alice-password-2", "Alice 2", aliceCode, true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("reused registration code = %v, want ErrInvalid", err)
	}
}

func TestRegister_SuppliedCodeRedeemedWhenVerificationOptional(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{})

	if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	// The anonymous registration code is issued only while the effective policy
	// requires verification; enable it just for minting, then relax again to
	// prove a supplied optional code is still redeemed.
	backend.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request code: %v", err)
	}
	code := codeFor(t, backend, "alice@example.com", "verify_email")
	backend.policy = api.RegistrationPolicy{}

	// A supplied wrong code is still refused even though no code is required.
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", flipCode(code), true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("supplied wrong code = %v, want ErrInvalid", err)
	}
	// A supplied right code is redeemed and marks the address verified.
	alice, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", code, true)
	if err != nil {
		t.Fatalf("register with optional code: %v", err)
	}
	if backend.users[alice.UserID].EmailVerifiedAt.IsZero() {
		t.Fatal("a redeemed optional code did not mark the address verified")
	}

	// A supplied code without an email address is refused.
	if _, err := module.RegisterVerified(ctx, "bob", "", "bob-password-1", "Bob", code, true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("code without email = %v, want ErrInvalid", err)
	}
}

func TestRegistrationPolicy_ErrorsFailClosed(t *testing.T) {
	ctx := context.Background()
	backend := newBackend()
	backend.policyErr = errors.New("policy store down")
	deps := backend.deps()
	deps.RegistrationGate = func(context.Context) (bool, error) { return true, nil }
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	// A policy read failure is api.ErrUnavailable, never a guessed default, and
	// it applies before the first-account bootstrap inserts anything.
	if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("register with failing policy = %v, want ErrUnavailable", err)
	}
	if userCount(backend) != 0 {
		t.Fatal("a failing policy still created an account")
	}
	if _, err := module.PublicSettings(ctx); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("public settings with failing policy = %v, want ErrUnavailable", err)
	}
	if _, err := module.RequestCode(ctx, "root@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("registration code with failing policy = %v, want ErrUnavailable", err)
	}

	// A nil policy source resolves to the strict policy (fail-closed) both for
	// admission and for the public projection. New requires a policy source, so
	// clear it on a wired module to model the defence-in-depth path.
	bareBackend := newBackend()
	bareDeps := bareBackend.deps()
	bareDeps.RegistrationGate = func(context.Context) (bool, error) { return false, nil }
	bare, err := New(bareDeps)
	if err != nil {
		t.Fatalf("new bare module: %v", err)
	}
	bare.deps.Policy = nil
	policy, err := bare.effectiveRegistrationPolicy(ctx)
	if err != nil {
		t.Fatalf("nil policy resolver: %v", err)
	}
	if !policy.RequireEmail || !policy.RequireVerification {
		t.Fatalf("nil policy = %+v, want email and verification both required", policy)
	}
	settings, err := bare.PublicSettings(ctx)
	if err != nil {
		t.Fatalf("nil policy public settings: %v", err)
	}
	if !settings.FirstUser || !settings.AllowRegister ||
		!settings.RequireEmailOnRegister || !settings.RequireVerificationOnRegister {
		t.Fatalf("nil policy settings = %+v", settings)
	}
}

// TestRequestRegistrationCode_DisabledVerificationFailsClosed pins that turning
// the verification-code switch off stops the anonymous registration code at the
// door: no row, no delivery, ErrDenied. Account-bound verify_email, password
// reset and change-email flows are not governed by the registration switch.
func TestRequestRegistrationCode_DisabledVerificationFailsClosed(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{})

	admin, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	beforeDeliveries := deliveryCount(backend)
	beforeRows := codeRowCount(backend)
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("registration code with verification off = %v, want ErrDenied", err)
	}
	if deliveryCount(backend) != beforeDeliveries || codeRowCount(backend) != beforeRows {
		t.Fatalf("disabled verification still issued a registration code (deliveries %d→%d, rows %d→%d)",
			beforeDeliveries, deliveryCount(backend), beforeRows, codeRowCount(backend))
	}

	// Requiring an email address does not turn the verification code back on.
	backend.policy = api.RegistrationPolicy{RequireEmail: true}
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("registration code with email-only policy = %v, want ErrDenied", err)
	}

	// Password reset stays available with the registration switch off.
	if _, err := module.RequestCode(ctx, "ghost@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
		t.Fatalf("password reset code with verification off: %v", err)
	}
	// The signed-in account can still verify its own address.
	if _, err := module.RequestAccountCode(ctx, admin.UserID, admin.ID, "", "email", "verify_email", "", api.RequestFingerprint{}); err != nil {
		t.Fatalf("account-bound verify_email code with registration switch off: %v", err)
	}
}

func TestPublicSettings_ProjectsEffectivePolicy(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name         string
		policy       api.RegistrationPolicy
		wantEmail    bool
		wantVerified bool
	}{
		{"relaxed", api.RegistrationPolicy{}, false, false},
		{"email_only", api.RegistrationPolicy{RequireEmail: true}, true, false},
		{"verification_only", api.RegistrationPolicy{RequireVerification: true}, true, true},
		{"strict", api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enabled := false // switch closed: bootstrap still opens
			module, _ := newGatedModuleWithPolicy(t, &enabled, tc.policy)

			settings, err := module.PublicSettings(ctx)
			if err != nil {
				t.Fatalf("public settings before bootstrap: %v", err)
			}
			if !settings.FirstUser || !settings.AllowRegister {
				t.Fatalf("bootstrap snapshot = %+v, want first_user and allow_register", settings)
			}
			if settings.RequireEmailOnRegister != tc.wantEmail || settings.RequireVerificationOnRegister != tc.wantVerified {
				t.Fatalf("bootstrap policy projection = email:%v verification:%v, want email:%v verification:%v",
					settings.RequireEmailOnRegister, settings.RequireVerificationOnRegister, tc.wantEmail, tc.wantVerified)
			}

			if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
				t.Fatalf("seed account: %v", err)
			}
			settings, err = module.PublicSettings(ctx)
			if err != nil {
				t.Fatalf("public settings after seed: %v", err)
			}
			if settings.FirstUser || settings.AllowRegister {
				t.Fatalf("closed-gate snapshot = %+v, want both false", settings)
			}
			if settings.RequireEmailOnRegister != tc.wantEmail || settings.RequireVerificationOnRegister != tc.wantVerified {
				t.Fatalf("closed-gate policy projection = email:%v verification:%v, want email:%v verification:%v",
					settings.RequireEmailOnRegister, settings.RequireVerificationOnRegister, tc.wantEmail, tc.wantVerified)
			}

			enabled = true
			settings, err = module.PublicSettings(ctx)
			if err != nil {
				t.Fatalf("public settings with open gate: %v", err)
			}
			if !settings.AllowRegister {
				t.Fatalf("open-gate snapshot = %+v, want allow_register", settings)
			}
			if settings.RequireEmailOnRegister != tc.wantEmail || settings.RequireVerificationOnRegister != tc.wantVerified {
				t.Fatalf("open-gate policy projection = email:%v verification:%v, want email:%v verification:%v",
					settings.RequireEmailOnRegister, settings.RequireVerificationOnRegister, tc.wantEmail, tc.wantVerified)
			}
		})
	}
}
