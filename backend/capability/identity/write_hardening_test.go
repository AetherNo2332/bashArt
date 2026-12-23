package identity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

// TestChangePassword_ConcurrentLoginCannotRestoreOldHash forces the exact
// interleaving the whole-row write used to lose: a login reads the account and
// verifies the old password, then pauses before its Update; a password rotation
// commits in between; the login's stale write must be refused by the credential
// snapshot CAS instead of restoring the old hash, and it must not mint a session.
func TestChangePassword_ConcurrentLoginCannotRestoreOldHash(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	account, err := module.Register(ctx, "dave", "dave@example.com", "old-password-1", "Dave")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	preRotation, err := backend.UserByID(ctx, account.UserID)
	if err != nil {
		t.Fatalf("snapshot before the race: %v", err)
	}

	loginPaused := make(chan struct{})
	releaseLogin := make(chan struct{})
	var pauseOnce sync.Once
	backend.updateBeforeApply = func(user, snapshot api.User, revokeSessions bool) {
		// The login's write is the non-revoking update that keeps the password
		// hash it verified and only stamps LastLoginAt.
		if !revokeSessions && user.PasswordHash == snapshot.PasswordHash &&
			user.LastLoginAt.After(snapshot.LastLoginAt) {
			pauseOnce.Do(func() {
				close(loginPaused)
				<-releaseLogin
			})
		}
	}

	loginErr := make(chan error, 1)
	go func() {
		_, err := module.Login(ctx, "dave", "old-password-1", api.RequestFingerprint{})
		loginErr <- err
	}()
	<-loginPaused

	fresh, err := module.ChangePassword(ctx, account.UserID, "old-password-1", "new-password-1")
	if err != nil {
		t.Fatalf("change password while the login is paused: %v", err)
	}
	close(releaseLogin)

	if err := <-loginErr; err == nil {
		t.Fatal("the stale login succeeded after the password rotation")
	} else if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("stale login error = %v, want ErrUnauthenticated", err)
	}

	stored, err := backend.UserByID(ctx, account.UserID)
	if err != nil {
		t.Fatalf("reload account: %v", err)
	}
	if err := module.passwords.Verify(stored.PasswordHash, "new-password-1"); err != nil {
		t.Fatalf("the stale login overwrote the rotated hash: %v", err)
	}
	if err := module.passwords.Verify(stored.PasswordHash, "old-password-1"); err == nil {
		t.Fatal("the old password hash is back after the concurrent login")
	}

	// The session insert carries the same snapshot guard: a session built from
	// the pre-rotation read can no longer be minted after the rotation.
	staleSession := api.Session{
		ID: "stale-session", UserID: account.UserID, TokenHash: "stale-token-hash",
		ExpiresAt: backend.now.Add(time.Hour), CreatedAt: backend.now, UpdatedAt: backend.now,
		User: preRotation,
	}
	if err := backend.Issue(ctx, staleSession); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("session minted for the pre-rotation snapshot = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.ResolveSession(ctx, fresh.Token); err != nil {
		t.Fatalf("fresh post-rotation session: %v", err)
	}
	if _, err := module.Login(ctx, "dave", "old-password-1", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("old password after the race = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.Login(ctx, "dave", "new-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("new password after the race: %v", err)
	}
	backend.updateBeforeApply = nil
}

// TestLogin_RateLimited proves the shared KV counter throttles password login
// per presented identifier: the first api.DefaultLoginAccountPerTenMinutes
// attempts may fail with the uniform credential error, the next one is
// api.ErrRateLimited (even with
// the right password), and an identifier with no account reaches the same
// threshold after the same number of attempts (no enumeration through 429).
func TestLogin_RateLimited(t *testing.T) {
	ctx := context.Background()
	module, _ := newModuleForTest(t)
	if _, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
		t.Fatalf("register alice: %v", err)
	}
	if _, err := module.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob"); err != nil {
		t.Fatalf("register bob: %v", err)
	}
	for attempt := 1; attempt <= int(api.DefaultLoginAccountPerTenMinutes); attempt++ {
		if _, err := module.Login(ctx, "alice", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("failed login %d = %v, want ErrUnauthenticated", attempt, err)
		}
	}
	if _, err := module.Login(ctx, "alice", "correct-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("login after the budget is spent = %v, want ErrRateLimited", err)
	}

	// A login identifier with no account pays the same attempt budget; the
	// threshold itself therefore says nothing about whether the account exists.
	for attempt := 1; attempt <= int(api.DefaultLoginAccountPerTenMinutes); attempt++ {
		if _, err := module.Login(ctx, "nobody@example.com", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("unknown login %d = %v, want ErrUnauthenticated", attempt, err)
		}
	}
	if _, err := module.Login(ctx, "nobody@example.com", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("unknown login after the budget is spent = %v, want ErrRateLimited", err)
	}
	// Another account keeps its own independent budget.
	if _, err := module.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{}); err != nil {
		t.Fatalf("unlimited account login: %v", err)
	}
}

// TestRegisterAndChangePassword_RateLimited pins the shared KV counter on the
// other two credential entry points: registration is budgeted per target email
// and change-password per account, so a brute-force loop on either one turns
// into api.ErrRateLimited after the same number of attempts.
func TestRegisterAndChangePassword_RateLimited(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, _ := newGatedModule(t, &enabled)
	if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice"); err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	alice, err := module.deps.Directory.UserByLogin(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("alice: %v", err)
	}

	for attempt := 1; attempt <= int(api.DefaultRegisterPerHour); attempt++ {
		// A wrong verify_email code fails inside Redeem, but only after the
		// registration attempt was counted against target@example.com.
		if _, err := module.RegisterVerified(ctx, "target", "target@example.com", "target-password-1", "", "000000", true); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("registration attempt %d = %v, want ErrInvalid", attempt, err)
		}
	}
	if _, err := module.RegisterVerified(ctx, "target", "target@example.com", "target-password-1", "", "000000", true); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("registration after the budget is spent = %v, want ErrRateLimited", err)
	}
	// A different email has its own budget.
	if _, err := module.RegisterVerified(ctx, "other", "other@example.com", "other-password-1", "", "000000", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("other email registration = %v, want ErrInvalid", err)
	}

	for attempt := 1; attempt <= int(passwordAttemptLimit); attempt++ {
		if _, err := module.ChangePassword(ctx, alice.ID, "wrong-current", "alice-password-2"); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("change-password attempt %d = %v, want ErrUnauthenticated", attempt, err)
		}
	}
	if _, err := module.ChangePassword(ctx, alice.ID, "alice-password-1", "alice-password-2"); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("change password after the budget is spent = %v, want ErrRateLimited", err)
	}
	if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("the rate-limited change-password attempts changed the password: %v", err)
	}
}

// TestResetPassword_NoEnumeration covers the T2.5 reset contract:
//   - the code is redeemed (the code row read/verified) before the account is
//     ever looked up: with no code row the directory is not consulted at all;
//   - unknown, suspended/passwordless and real targets get the same 202 fake
//     ticket on the request side, with nothing stored or delivered for the fake;
//   - wrong-code attempts on a real account and attempts on a target without an
//     account return the identical ErrInvalid for the same number of tries and
//     then the identical ErrRateLimited together (the KV counter is keyed by the
//     presented target and is bumped before any lookup), closing the 429 oracle;
//   - a successful redemption rotates the password and revokes every session.
func TestResetPassword_NoEnumeration(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	for _, user := range []struct {
		username, email, hash string
		status                string
	}{
		{"alice", "alice@example.com", "", "active"},
		{"bob", "bob@example.com", "", "active"},
	} {
		if _, err := module.Register(ctx, user.username, user.email, user.username+"-password-1", user.username); err != nil {
			t.Fatalf("register %s: %v", user.username, err)
		}
	}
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

	// Request side: a target with no usable account gets a challenge-shaped fake
	// ticket, stores no row and delivers no message.
	for _, target := range []string{"ghost@example.com", "suspended@example.com", "oauth@example.com"} {
		beforeDeliveries, beforeCodes := deliveryCount(backend), codeRowCount(backend)
		challenge, err := module.RequestCode(ctx, target, "email", "reset_password", api.RequestFingerprint{})
		if err != nil {
			t.Fatalf("reset code request for %q = %v, want a silent fake ticket", target, err)
		}
		if challenge.ID == "" || challenge.Target != target || challenge.Purpose != "reset_password" || challenge.ExpiresAt.IsZero() {
			t.Fatalf("fake ticket for %q = %+v", target, challenge)
		}
		if deliveryCount(backend) != beforeDeliveries || codeRowCount(backend) != beforeCodes {
			t.Fatalf("fake ticket for %q stored a row or delivered a message", target)
		}
	}

	// Redemption first, account lookup after: without a reset code row the
	// directory is never consulted, and the answer is the same uniform invalid.
	lookupsBefore := backend.lookupCount()
	if err := module.ResetPassword(ctx, "ghost@example.com", "123456", "new-password-1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown reset target = %v, want ErrInvalid", err)
	}
	if backend.lookupCount() != lookupsBefore {
		t.Fatalf("ResetPassword looked the account up before redeeming a code (%d lookups)", backend.lookupCount()-lookupsBefore)
	}

	// The real account gets a reset code. From here on, a wrong code on the real
	// account and any code on a target with no row must behave identically at
	// every attempt, including the 429 threshold.
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request reset code for alice: %v", err)
	}
	aliceCode := codeFor(t, backend, "alice@example.com", "reset_password")
	lookupsBefore = backend.lookupCount()
	for attempt := 1; attempt <= int(resetAttemptLimit); attempt++ {
		wrong := module.ResetPassword(ctx, "alice@example.com", flipCode(aliceCode), "alice-password-2")
		ghost := module.ResetPassword(ctx, "ghost-b@example.com", "123456", "ghost-password-1")
		if !errors.Is(wrong, api.ErrInvalid) || !errors.Is(ghost, api.ErrInvalid) {
			t.Fatalf("attempt %d: wrong-code=%v unknown=%v, want both ErrInvalid", attempt, wrong, ghost)
		}
		if wrong.Error() != ghost.Error() {
			t.Fatalf("attempt %d enumeration leak: wrong-code %q vs unknown %q", attempt, wrong, ghost)
		}
	}
	if backend.lookupCount() != lookupsBefore {
		t.Fatalf("failed reset attempts consulted the account table (%d lookups)", backend.lookupCount()-lookupsBefore)
	}
	wrongLimited := module.ResetPassword(ctx, "alice@example.com", flipCode(aliceCode), "alice-password-2")
	ghostLimited := module.ResetPassword(ctx, "ghost-b@example.com", "123456", "ghost-password-1")
	if !errors.Is(wrongLimited, api.ErrRateLimited) || !errors.Is(ghostLimited, api.ErrRateLimited) {
		t.Fatalf("exhausted attempts: wrong-code=%v unknown=%v, want both ErrRateLimited", wrongLimited, ghostLimited)
	}
	if wrongLimited.Error() != ghostLimited.Error() {
		t.Fatalf("429 enumeration leak: wrong-code %q vs unknown %q", wrongLimited, ghostLimited)
	}
	if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("alice's password changed without a valid code: %v", err)
	}

	// A freshly issued code still resets the password: redeem the code and only
	// then look the account up, rotate the hash and revoke every session.
	if _, err := module.RequestCode(ctx, "bob@example.com", "email", "reset_password", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request reset code for bob: %v", err)
	}
	bobCode := codeFor(t, backend, "bob@example.com", "reset_password")
	lookupsBefore = backend.lookupCount()
	if err := module.ResetPassword(ctx, "bob@example.com", bobCode, "bob-password-2"); err != nil {
		t.Fatalf("reset with the right code: %v", err)
	}
	if backend.lookupCount() <= lookupsBefore {
		t.Fatal("a successful redemption never looked the account up")
	}
	if _, err := module.Login(ctx, "bob", "bob-password-1", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("old bob password after reset = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.Login(ctx, "bob", "bob-password-2", api.RequestFingerprint{}); err != nil {
		t.Fatalf("new bob password after reset: %v", err)
	}
}
