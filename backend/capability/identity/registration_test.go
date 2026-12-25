package identity

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"bashart/backend/capability/identity/api"
)

// newGatedModule builds a real module over the in-memory ports with the
// registration switch wired to a controllable gate. The gate pointer lets a test
// flip sms_email_registration between requests, exactly like an admin write to
// policysettings would.
func newGatedModule(t *testing.T, enabled *bool) (*Module, *memoryBackend) {
	t.Helper()
	return newGatedModuleWithPolicy(t, enabled, api.RegistrationPolicy{})
}

// newGatedModuleWithPolicy is newGatedModule with an explicit registration
// policy, so one test can pin the strict email+verification admission while
// another exercises a relaxed policy.
func newGatedModuleWithPolicy(t *testing.T, enabled *bool, policy api.RegistrationPolicy) (*Module, *memoryBackend) {
	t.Helper()
	backend := newBackend()
	backend.policy = policy
	deps := backend.deps()
	deps.RegistrationGate = func(context.Context) (bool, error) { return *enabled, nil }
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new gated module: %v", err)
	}
	return module, backend
}

var sixDigits = regexp.MustCompile(`[0-9]{6}`)

// codeFor reads back the plaintext six-digit code of the newest delivery for a
// target and purpose. The plaintext never lives in the row (only its hash does),
// so reading the delivered message is the only way a test can play the user.
func codeFor(t *testing.T, backend *memoryBackend, to, purpose string) string {
	t.Helper()
	backend.mu.Lock()
	defer backend.mu.Unlock()
	for i := len(backend.deliveries) - 1; i >= 0; i-- {
		delivery := backend.deliveries[i]
		if delivery.To != to || delivery.Template != purpose {
			continue
		}
		code := sixDigits.FindString(delivery.Body)
		if code == "" {
			t.Fatalf("delivery body has no six-digit code: %q", delivery.Body)
		}
		return code
	}
	t.Fatalf("no %q delivery for %q (deliveries: %d)", purpose, to, len(backend.deliveries))
	return ""
}

func flipCode(code string) string {
	last := code[len(code)-1]
	if last == '9' {
		last = '0'
	} else {
		last++
	}
	return code[:len(code)-1] + string(last)
}

func deliveryCount(backend *memoryBackend) int {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return len(backend.deliveries)
}

func codeRowCount(backend *memoryBackend) int {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return len(backend.codes)
}

func userCount(backend *memoryBackend) int {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return len(backend.users)
}

// TestRegister_RequiresEmailCodeAndTerms proves the self-registration admission
// closes all three conditions together: the terms agreement, a code delivered
// for the exact address (purpose "verify_email"), and a single use of that code.
func TestRegister_RequiresEmailCodeAndTerms(t *testing.T) {
	ctx := context.Background()
	enabled := true
	// Strict admission: both the address and a verify_email code are mandatory.
	module, backend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{
		RequireEmail:        true,
		RequireVerification: true,
	})

	// The trusted in-process Register seeds the first administrator, as the
	// composition root's bootstrap does. From here on self-registration is gated.
	if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request registration code: %v", err)
	}
	code := codeFor(t, backend, "alice@example.com", "verify_email")
	seeded := userCount(backend)

	// Terms refused even though the code is right, and the code is not spent.
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", code, false); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("register without accepted terms = %v, want ErrInvalid", err)
	}
	if userCount(backend) != seeded {
		t.Fatal("a registration without accepted terms created an account")
	}

	// Terms accepted but no code.
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("register without email code = %v, want ErrInvalid", err)
	}

	// Terms accepted, wrong code.
	if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", flipCode(code), true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("register with a wrong email code = %v, want ErrInvalid", err)
	}
	if userCount(backend) != seeded {
		t.Fatal("a rejected registration created an account")
	}

	// Terms accepted and the delivered code: the account is created and the
	// address is verified in the same step.
	account, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", code, true)
	if err != nil {
		t.Fatalf("register with code and terms: %v", err)
	}
	alice := backend.users[account.UserID]
	if alice.EmailVerifiedAt.IsZero() {
		t.Fatal("EmailVerifiedAt is zero after registering with a verify_email code")
	}
	if alice.Role != "user" {
		t.Fatalf("second account role = %q, want user", alice.Role)
	}
	profile, err := module.Profile(ctx, account.UserID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if !profile.EmailVerified {
		t.Fatal("Profile.EmailVerified is false after registering with a verify_email code")
	}

	// The code is one-shot: the same value cannot register a second account.
	if _, err := module.RegisterVerified(ctx, "alice2", "alice@example.com", "alice-password-2", "Alice 2", code, true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("reusing a consumed registration code = %v, want ErrInvalid", err)
	}
}

// TestRegister_VerifyEmailSetsTimestamp covers both ways a verify_email code
// sets EmailVerifiedAt: already signed in (bootstrap admin verifying later), and
// at account creation (second account registering with the code).
func TestRegister_VerifyEmailSetsTimestamp(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)

	// The first account bootstraps the administrator without a code: the switch
	// and the code gate are exempt, and the address starts unverified.
	admin, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true)
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	if !backend.users[admin.UserID].EmailVerifiedAt.IsZero() {
		t.Fatal("bootstrap admin without a code was marked verified")
	}
	// A verify_email code is only ever issued for the account's own address.
	if _, err := module.RequestAccountCode(ctx, admin.UserID, admin.ID, "someone-else@example.com", "email", "verify_email", "", api.RequestFingerprint{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("verify_email request for a foreign address = %v, want ErrInvalid", err)
	}

	// Signed-in verification: request a code bound to the admin's own session.
	if _, err := module.RequestAccountCode(ctx, admin.UserID, admin.ID, "", "email", "verify_email", "", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request verify_email code: %v", err)
	}
	code := codeFor(t, backend, "root@example.com", "verify_email")
	if err := module.VerifyEmail(ctx, admin.UserID, admin.ID, flipCode(code)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("VerifyEmail with wrong code = %v, want ErrInvalid", err)
	}
	if err := module.VerifyEmail(ctx, admin.UserID, admin.ID, code); err != nil {
		t.Fatalf("VerifyEmail: %v", err)
	}
	verified := backend.users[admin.UserID]
	if verified.EmailVerifiedAt.IsZero() {
		t.Fatal("VerifyEmail did not set EmailVerifiedAt")
	}
	if !verified.EmailVerifiedAt.Equal(backend.now) {
		t.Fatalf("EmailVerifiedAt = %s, want %s", verified.EmailVerifiedAt, backend.now)
	}
	profile, err := module.Profile(ctx, admin.UserID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if !profile.EmailVerified {
		t.Fatal("Profile.EmailVerified is false after VerifyEmail")
	}

	// A spent code cannot be replayed, and a verified address mints no more codes.
	if err := module.VerifyEmail(ctx, admin.UserID, admin.ID, code); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("replayed VerifyEmail code = %v, want ErrInvalid", err)
	}
	if _, err := module.RequestAccountCode(ctx, admin.UserID, admin.ID, "", "email", "verify_email", "", api.RequestFingerprint{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("verify_email request on an already verified address = %v, want ErrInvalid", err)
	}

	// Registration path: the second account sends the code at creation. The
	// registration verify_email code is only issued while the effective policy
	// requires verification, so turn the switch on for this leg.
	backend.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	if _, err := module.RequestCode(ctx, "bob@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request registration code: %v", err)
	}
	bobCode := codeFor(t, backend, "bob@example.com", "verify_email")
	bob, err := module.RegisterVerified(ctx, "bob", "bob@example.com", "bob-password-1", "Bob", bobCode, true)
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	bobRow := backend.users[bob.UserID]
	if bobRow.EmailVerifiedAt.IsZero() {
		t.Fatal("EmailVerifiedAt is zero after registering with a verify_email code")
	}
	if bobRow.EmailVerifiedAt.Before(backend.now) || bobRow.EmailVerifiedAt.After(backend.now) {
		t.Fatalf("EmailVerifiedAt = %s, want %s", bobRow.EmailVerifiedAt, backend.now)
	}

	// A bootstrap admin who supplies a registration code gets a verified address
	// immediately; a bad code stops the bootstrap before any account is created.
	t.Run("bootstrap_with_code", func(t *testing.T) {
		enabled := true
		fresh, freshBackend := newGatedModuleWithPolicy(t, &enabled, api.RegistrationPolicy{
			RequireEmail:        true,
			RequireVerification: true,
		})
		if _, err := fresh.RequestCode(ctx, "root@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
			t.Fatalf("bootstrap code request: %v", err)
		}
		bootstrapCode := codeFor(t, freshBackend, "root@example.com", "verify_email")
		if _, err := fresh.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", flipCode(bootstrapCode), true); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("bootstrap with a wrong code = %v, want ErrInvalid", err)
		}
		if userCount(freshBackend) != 0 {
			t.Fatal("a bad bootstrap code still created the admin account")
		}
		adminSession, err := fresh.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", bootstrapCode, true)
		if err != nil {
			t.Fatalf("bootstrap with the delivered code: %v", err)
		}
		if row := freshBackend.users[adminSession.UserID]; row.Role != "admin" || row.EmailVerifiedAt.IsZero() {
			t.Fatalf("bootstrap admin with code = role %q verified %s", row.Role, row.EmailVerifiedAt)
		}
	})
}

// TestRegister_RespectsRegistrationSwitch pins sms_email_registration semantics:
// the first account always bootstraps, every later self-registration needs an
// explicitly open switch, and a missing or failing gate is fail-closed.
func TestRegister_RespectsRegistrationSwitch(t *testing.T) {
	ctx := context.Background()

	t.Run("disabled_after_bootstrap", func(t *testing.T) {
		enabled := false
		module, backend := newGatedModule(t, &enabled)
		if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); err != nil {
			t.Fatalf("bootstrap with the switch off: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("registration code with the switch off = %v, want ErrDenied", err)
		}
		if deliveryCount(backend) != 0 {
			t.Fatal("a disabled registration switch still sent a code")
		}
		if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "123456", true); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("register with the switch off = %v, want ErrDenied", err)
		}
		if userCount(backend) != 1 {
			t.Fatalf("accounts = %d, want 1 after a refused registration", userCount(backend))
		}
		// The trusted in-process entry is deliberately not gated: the
		// composition bootstrap and admin fixtures call it directly.
		if _, err := module.Register(ctx, "trusted", "trusted@example.com", "trusted-password-1", ""); err != nil {
			t.Fatalf("trusted Register after the switch closed: %v", err)
		}
	})

	t.Run("absent_gate_fails_closed", func(t *testing.T) {
		backend := newBackend()
		module, err := New(backend.deps()) // RegistrationGate is nil
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); err != nil {
			t.Fatalf("bootstrap without a gate: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("registration code without a gate = %v, want ErrDenied", err)
		}
		if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "123456", true); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("register without a gate = %v, want ErrDenied", err)
		}
	})

	t.Run("gate_failure_is_unavailable", func(t *testing.T) {
		backend := newBackend()
		deps := backend.deps()
		deps.RegistrationGate = func(context.Context) (bool, error) { return false, errors.New("settings store down") }
		module, err := New(deps)
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("registration code with a failing gate = %v, want ErrUnavailable", err)
		}
		if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", "123456", true); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("register with a failing gate = %v, want ErrUnavailable", err)
		}
	})

	t.Run("opening_the_switch_opens_registration", func(t *testing.T) {
		enabled := false
		module, backend := newGatedModule(t, &enabled)
		if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
		enabled = true
		backend.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "verify_email", api.RequestFingerprint{}); err != nil {
			t.Fatalf("registration code after opening the switch: %v", err)
		}
		code := codeFor(t, backend, "alice@example.com", "verify_email")
		if _, err := module.RegisterVerified(ctx, "alice", "alice@example.com", "alice-password-1", "Alice", code, true); err != nil {
			t.Fatalf("register after opening the switch: %v", err)
		}
	})

	t.Run("existing_address_gets_no_registration_code", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		if _, err := module.RegisterVerified(ctx, "root", "root@example.com", "root-password-1", "Root", "", true); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
		before := deliveryCount(backend)
		if _, err := module.RequestCode(ctx, "root@example.com", "email", "verify_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("registration code for a taken address = %v, want ErrConflict", err)
		}
		if deliveryCount(backend) != before {
			t.Fatal("a registration code was delivered for an already registered address")
		}
	})
}
