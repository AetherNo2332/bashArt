package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session"
	"bashart/backend/capability/identity/verification"
)

// TestChangeEmail_RequiresReauthAndBoundCode proves that a change-email code is
// useless without the account's own credentials: the request needs the current
// password (or a session re-authenticated within five minutes for an account
// with no password), and the code is bound to the user, the session and the
// credential snapshot it was issued under.
func TestChangeEmail_RequiresReauthAndBoundCode(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)

	alice, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}

	// The anonymous code endpoint never mints a change-email code.
	if _, err := module.RequestCode(ctx, "new@example.com", "email", "change_email", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("anonymous change_email request = %v, want ErrUnauthenticated", err)
	}

	// Requesting the code needs the current password.
	if _, err := module.RequestAccountCode(ctx, alice.UserID, alice.ID, "new@example.com", "email", "change_email", "", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("change_email request without a password = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.RequestAccountCode(ctx, alice.UserID, alice.ID, "new@example.com", "email", "change_email", "wrong-password", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("change_email request with a wrong password = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.RequestAccountCode(ctx, alice.UserID, alice.ID, "new@example.com", "email", "change_email", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("change_email request with the right password: %v", err)
	}
	code := codeFor(t, backend, "new@example.com", "change_email")

	// Redeeming the code also needs the current password, even with the right
	// code and the right session.
	if err := module.ChangeEmail(ctx, alice.UserID, alice.ID, "new@example.com", code, ""); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("ChangeEmail without a password = %v, want ErrUnauthenticated", err)
	}
	if err := module.ChangeEmail(ctx, alice.UserID, alice.ID, "new@example.com", code, "wrong-password"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("ChangeEmail with a wrong password = %v, want ErrUnauthenticated", err)
	}

	// The code is bound to the session that requested it: another session of
	// the same account cannot redeem it, even with the right password.
	other, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{})
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	if err := module.ChangeEmail(ctx, alice.UserID, other.ID, "new@example.com", code, "alice-password-1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("ChangeEmail from a foreign session = %v, want ErrInvalid", err)
	}

	// The code is bound to the account: another user cannot redeem it.
	bob, err := module.Register(ctx, "bob", "bob@example.com", "bob-password-1", "Bob")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	if err := module.ChangeEmail(ctx, bob.UserID, bob.ID, "new@example.com", code, "bob-password-1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("ChangeEmail by another account = %v, want ErrInvalid", err)
	}

	// The code is bound to its target: it cannot change to another address.
	if err := module.ChangeEmail(ctx, alice.UserID, alice.ID, "other@example.com", code, "alice-password-1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("ChangeEmail with a code for another target = %v, want ErrInvalid", err)
	}

	// The rejected attempts did not burn the real owner's code: the original
	// session and password still complete the change.
	if err := module.ChangeEmail(ctx, alice.UserID, alice.ID, "new@example.com", code, "alice-password-1"); err != nil {
		t.Fatalf("ChangeEmail with the right session/password/code: %v", err)
	}
	updated := backend.users[alice.UserID]
	if updated.Email != "new@example.com" {
		t.Fatalf("email = %q, want new@example.com", updated.Email)
	}
	if updated.EmailVerifiedAt.IsZero() {
		t.Fatal("EmailVerifiedAt is zero after a change-email code was redeemed")
	}
	// Every session was revoked in the same port call, and the new address logs in.
	for name, token := range map[string]string{"first": alice.Token, "second": other.Token} {
		if _, err := module.ResolveSession(ctx, token); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("%s session still resolves after the email change: %v", name, err)
		}
	}
	if _, err := module.Login(ctx, "new@example.com", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("login with the new address: %v", err)
	}

	// The credential snapshot is part of the binding: a code issued under a
	// password that has since rotated is dead, even for the same user+session.
	t.Run("credential_snapshot_binding", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		carol, err := module.Register(ctx, "carol", "carol@example.com", "carol-password-1", "Carol")
		if err != nil {
			t.Fatalf("register carol: %v", err)
		}
		if _, err := module.RequestAccountCode(ctx, carol.UserID, carol.ID, "carol-new@example.com", "email", "change_email", "carol-password-1", api.RequestFingerprint{}); err != nil {
			t.Fatalf("request change_email code: %v", err)
		}
		code := codeFor(t, backend, "carol-new@example.com", "change_email")
		rotated, err := module.passwords.Hash("carol-password-2")
		if err != nil {
			t.Fatalf("hash rotated password: %v", err)
		}
		// Simulate a credential rotation that did not revoke this session row;
		// this isolates the credential snapshot from the revocation path.
		row := backend.users[carol.UserID]
		row.PasswordHash = rotated
		backend.seedUser(row)
		if err := module.ChangeEmail(ctx, carol.UserID, carol.ID, "carol-new@example.com", code, "carol-password-2"); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("change_email code after a credential rotation = %v, want ErrInvalid", err)
		}
		if backend.users[carol.UserID].Email != "carol@example.com" {
			t.Fatal("an outdated credential snapshot still changed the email")
		}
	})

	// Passwordless (federated) accounts have no password to ask for: the stored
	// session's five-minute reauthentication window is the authorization, and
	// it is enforced against the session row rather than a caller-supplied flag.
	t.Run("reauth_window_for_passwordless_account", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		federated := api.User{
			ID: "fed-1", Username: "fed_user", Email: "fed@example.com", DisplayName: "Fed",
			AvatarMode: "preset", Role: "user", Status: "active", UserGroup: "default",
			CreatedAt: backend.now, UpdatedAt: backend.now,
		}
		backend.seedUser(federated)

		stale, err := module.sessions.Issue(ctx, session.IssueRequest{UserID: federated.ID, Snapshot: federated})
		if err != nil {
			t.Fatalf("issue stale session: %v", err)
		}
		if _, err := module.RequestAccountCode(ctx, federated.ID, stale.ID, "fed-new@example.com", "email", "change_email", "", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("passwordless account without reauth = %v, want ErrUnauthenticated", err)
		}

		reauth, err := module.sessions.Issue(ctx, session.IssueRequest{UserID: federated.ID, ReauthenticatedAt: backend.now, Snapshot: federated})
		if err != nil {
			t.Fatalf("issue reauthenticated session: %v", err)
		}
		if _, err := module.RequestAccountCode(ctx, federated.ID, reauth.ID, "fed-new@example.com", "email", "change_email", "", api.RequestFingerprint{}); err != nil {
			t.Fatalf("passwordless account with a reauthenticated session: %v", err)
		}
		code := codeFor(t, backend, "fed-new@example.com", "change_email")

		// Five minutes later the window is closed.
		backend.now = backend.now.Add(5*time.Minute + time.Second)
		if err := module.ChangeEmail(ctx, federated.ID, reauth.ID, "fed-new@example.com", code, ""); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("reauth window expired = %v, want ErrUnauthenticated", err)
		}

		// A fresh reauthentication on a new session (its own binding) succeeds.
		reauth2, err := module.sessions.Issue(ctx, session.IssueRequest{UserID: federated.ID, ReauthenticatedAt: backend.now, Snapshot: federated})
		if err != nil {
			t.Fatalf("issue second reauthenticated session: %v", err)
		}
		if _, err := module.RequestAccountCode(ctx, federated.ID, reauth2.ID, "fed-new2@example.com", "email", "change_email", "", api.RequestFingerprint{}); err != nil {
			t.Fatalf("request with refreshed reauth: %v", err)
		}
		code2 := codeFor(t, backend, "fed-new2@example.com", "change_email")
		if err := module.ChangeEmail(ctx, federated.ID, reauth2.ID, "fed-new2@example.com", code2, ""); err != nil {
			t.Fatalf("ChangeEmail within the reauth window: %v", err)
		}
		if got := backend.users[federated.ID]; got.Email != "fed-new2@example.com" || got.EmailVerifiedAt.IsZero() {
			t.Fatalf("passwordless account after ChangeEmail = %+v", got)
		}
	})

	// A password account does not get the reauth shortcut: even a session that
	// was just re-authenticated by ChangePassword still has to present the
	// password for an email change.
	t.Run("password_account_still_needs_password", func(t *testing.T) {
		enabled := true
		module, _ := newGatedModule(t, &enabled)
		dave, err := module.Register(ctx, "dave", "dave@example.com", "dave-password-1", "Dave")
		if err != nil {
			t.Fatalf("register dave: %v", err)
		}
		fresh, err := module.ChangePassword(ctx, dave.UserID, "dave-password-1", "dave-password-2")
		if err != nil {
			t.Fatalf("change password: %v", err)
		}
		if fresh.ReauthenticatedAt.IsZero() {
			t.Fatal("ChangePassword did not mark the fresh session reauthenticated")
		}
		if _, err := module.RequestAccountCode(ctx, dave.UserID, fresh.ID, "dave-new@example.com", "email", "change_email", "", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("password account with a reauthenticated session but no password = %v, want ErrUnauthenticated", err)
		}
	})
}

// TestResetPassword_NoAccountEnumeration proves the reset flow does not reveal
// whether an address has an account: request-code answers identically and sends
// nothing for unknown/suspended/passwordless accounts, and ResetPassword answers
// with the same error as a wrong code. It also proves reset codes are bound to
// the account's credential snapshot and that unbound codes are refused.
func TestResetPassword_NoAccountEnumeration(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)

	alice, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	// Suspended and passwordless accounts are seeded directly: there is no
	// self-service path that produces either row shape here.
	backend.seedUser(api.User{
		ID: "u-suspended", Username: "suspended", Email: "suspended@example.com", Role: "user",
		Status: "suspended", AvatarMode: "preset", UserGroup: "default",
		PasswordHash: "$2a$10$fixture-suspended", CreatedAt: backend.now, UpdatedAt: backend.now,
	})
	backend.seedUser(api.User{
		ID: "u-oauth", Username: "oauth_user", Email: "oauth@example.com", Role: "user",
		Status: "active", AvatarMode: "preset", UserGroup: "default",
		CreatedAt: backend.now, UpdatedAt: backend.now,
	})

	// Unknown, suspended and passwordless targets all get a challenge-shaped
	// answer, store no row and trigger no delivery.
	for _, target := range []string{"ghost@example.com", "suspended@example.com", "oauth@example.com"} {
		beforeDeliveries, beforeCodes := deliveryCount(backend), codeRowCount(backend)
		challenge, err := module.RequestCode(ctx, target, "email", "reset_password", api.RequestFingerprint{})
		if err != nil {
			t.Fatalf("reset code for %q = %v, want a silent fake ticket", target, err)
		}
		if challenge.ID == "" || challenge.Target != target || challenge.Purpose != "reset_password" || challenge.ExpiresAt.IsZero() {
			t.Fatalf("fake ticket for %q = %+v", target, challenge)
		}
		if deliveryCount(backend) != beforeDeliveries {
			t.Fatalf("a reset code was delivered for %q", target)
		}
		if codeRowCount(backend) != beforeCodes {
			t.Fatalf("a reset code row was stored for %q", target)
		}
	}

	// The failure of a reset attempt is the same error for a target without an
	// account and for a real account with a wrong code.
	unknownErr := module.ResetPassword(ctx, "ghost@example.com", "123456", "new-password-1")
	wrongCodeErr := module.ResetPassword(ctx, "alice@example.com", "123456", "new-password-1")
	if !errors.Is(unknownErr, api.ErrInvalid) || !errors.Is(wrongCodeErr, api.ErrInvalid) {
		t.Fatalf("reset errors: unknown=%v wrong code=%v, want both ErrInvalid", unknownErr, wrongCodeErr)
	}
	if unknownErr.Error() != wrongCodeErr.Error() {
		t.Fatalf("enumeration leak: unknown error %q vs wrong-code error %q", unknownErr, wrongCodeErr)
	}
	for _, target := range []string{"suspended@example.com", "oauth@example.com"} {
		if err := module.ResetPassword(ctx, target, "123456", "new-password-1"); !errors.Is(err, api.ErrInvalid) || err.Error() != unknownErr.Error() {
			t.Fatalf("reset error for %q = %v, want the uniform %v", target, err, unknownErr)
		}
	}

	// A real reset code: wrong code and weak password do not spend it.
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request reset code: %v", err)
	}
	code := codeFor(t, backend, "alice@example.com", "reset_password")
	if err := module.ResetPassword(ctx, "alice@example.com", code, "short"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("weak new password = %v, want ErrInvalid", err)
	}
	if err := module.ResetPassword(ctx, "alice@example.com", flipCode(code), "alice-password-2"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("wrong reset code = %v, want ErrInvalid", err)
	}
	if err := module.ResetPassword(ctx, "alice@example.com", code, "alice-password-2"); err != nil {
		t.Fatalf("reset with the right code: %v", err)
	}

	// Old password is dead, new password works, every session was revoked.
	if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("old password after reset = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.Login(ctx, "alice", "alice-password-2", api.RequestFingerprint{}); err != nil {
		t.Fatalf("new password after reset: %v", err)
	}
	if _, err := module.ResolveSession(ctx, alice.Token); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("pre-reset session still resolves: %v", err)
	}
	// The consumed code cannot be replayed.
	if err := module.ResetPassword(ctx, "alice@example.com", code, "alice-password-3"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("replayed reset code = %v, want ErrInvalid", err)
	}

	t.Run("fake_tickets_share_the_throttle", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		if _, err := module.RequestCode(ctx, "ghost@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
			t.Fatalf("first fake ticket: %v", err)
		}
		if _, err := module.RequestCode(ctx, "ghost@example.com", "email", "reset_password", api.RequestFingerprint{}); !errors.Is(err, api.ErrRateLimited) {
			t.Fatalf("second fake ticket = %v, want ErrRateLimited (same throttle as a real account)", err)
		}
		if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", ""); err != nil {
			t.Fatalf("register alice: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
			t.Fatalf("first real reset ticket: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "reset_password", api.RequestFingerprint{}); !errors.Is(err, api.ErrRateLimited) {
			t.Fatalf("second real reset ticket = %v, want ErrRateLimited", err)
		}
		_ = backend
	})

	t.Run("code_is_bound_to_the_credential_snapshot", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		alice, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
		if err != nil {
			t.Fatalf("register alice: %v", err)
		}
		if _, err := module.RequestCode(ctx, "alice@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
			t.Fatalf("request reset code: %v", err)
		}
		code := codeFor(t, backend, "alice@example.com", "reset_password")
		if _, err := module.ChangePassword(ctx, alice.UserID, "alice-password-1", "alice-password-2"); err != nil {
			t.Fatalf("change password: %v", err)
		}
		if err := module.ResetPassword(ctx, "alice@example.com", code, "alice-password-3"); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("reset code issued before the password rotation = %v, want ErrInvalid", err)
		}
		if _, err := module.Login(ctx, "alice", "alice-password-2", api.RequestFingerprint{}); err != nil {
			t.Fatalf("the rotated password must still work: %v", err)
		}
	})

	t.Run("unbound_code_is_refused", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", ""); err != nil {
			t.Fatalf("register alice: %v", err)
		}
		// A code minted through the generic verification entry without an account
		// binding (the pre-T2.3 row shape) must never reset a password.
		if _, err := module.codes.Issue(ctx, verification.Request{
			Target: "alice@example.com", Channel: "email", Purpose: "reset_password",
		}); err != nil {
			t.Fatalf("issue unbound code: %v", err)
		}
		legacy := codeFor(t, backend, "alice@example.com", "reset_password")
		if err := module.ResetPassword(ctx, "alice@example.com", legacy, "alice-password-2"); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("unbound reset code = %v, want ErrInvalid", err)
		}
		if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{}); err != nil {
			t.Fatalf("the account password must be unchanged: %v", err)
		}
	})
}
