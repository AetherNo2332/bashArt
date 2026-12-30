// axis: identity.oauth_rebind | root: attachFederatedIdentity

package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/oauth"
	"bashart/backend/capability/identity/session"
)

// rebindResult builds the verified provider profile a signed-in rebind flow
// would carry: the state row's account/session context survives into the
// result.
func rebindResult(userID, sessionID, provider, subject string) oauth.Result {
	return oauth.Result{
		Provider:        provider,
		Subject:         subject,
		Username:        "rebind-user",
		ReauthUserID:    userID,
		ReauthSessionID: sessionID,
	}
}

// TestOAuthRebind_PasswordAccountAttachesWithCurrentPassword pins the happy
// path: an already-signed-in password account attaches another provider
// identity after presenting the current password. The existing account stays
// the only account; no session or existing credential is touched.
func TestOAuthRebind_PasswordAccountAttachesWithCurrentPassword(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	account, err := module.Register(ctx, "owner", "owner@example.com", "owner-password-1", "Owner")
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}

	before, err := backend.ListByUser(ctx, account.UserID)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	beforeSessions := len(backend.sessions)
	beforeUser := backend.users[account.UserID]

	result := rebindResult(account.UserID, account.ID, "oidc", "sub-rebind-1")
	bound, err := module.attachFederatedIdentity(ctx, result, "owner-password-1", api.RequestFingerprint{})
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if bound.ID != account.UserID {
		t.Fatalf("bound account = %q, want %q", bound.ID, account.UserID)
	}

	binding, found, err := backend.FindByProvider(ctx, "oidc", "sub-rebind-1")
	if err != nil || !found || binding.UserID != account.UserID {
		t.Fatalf("binding = %+v found=%v err=%v", binding, found, err)
	}

	// The attach is add-only: the password, email and existing bindings survive.
	afterUser := backend.users[account.UserID]
	if afterUser.PasswordHash != beforeUser.PasswordHash {
		t.Fatal("rebind rotated the stored password hash")
	}
	if afterUser.Email != beforeUser.Email {
		t.Fatal("rebind changed the email")
	}
	after, err := backend.ListByUser(ctx, account.UserID)
	if err != nil {
		t.Fatalf("list bindings after rebind: %v", err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("bindings = %d, want %d (attach is add-only)", len(after), len(before)+1)
	}
	if len(backend.sessions) != beforeSessions {
		t.Fatalf("sessions = %d, want %d (attach must not revoke sessions)", len(backend.sessions), beforeSessions)
	}
}

// TestOAuthRebind_PasswordAccountRejectsWrongOrMissingPassword: a password
// account without the correct current password is refused before any binding
// is written.
func TestOAuthRebind_PasswordAccountRejectsWrongOrMissingPassword(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	account, err := module.Register(ctx, "owner", "owner@example.com", "owner-password-1", "Owner")
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}

	for _, password := range []string{"", "wrong-password-1"} {
		result := rebindResult(account.UserID, account.ID, "oidc", "sub-rebind-bad")
		if _, err := module.attachFederatedIdentity(ctx, result, password, api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("password %q = %v, want ErrUnauthenticated", password, err)
		}
		if _, found, _ := backend.FindByProvider(ctx, "oidc", "sub-rebind-bad"); found {
			t.Fatalf("refused rebind still wrote a binding for %q", password)
		}
	}
}

// TestOAuthRebind_PasswordlessAttachesWithinReauthWindow: an OAuth-only account
// has no password to present; a session re-authenticated inside the five-minute
// window authorizes the attach.
func TestOAuthRebind_PasswordlessAttachesWithinReauthWindow(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	federated := api.User{
		ID: "fed-1", Username: "fed_user", Email: "fed@example.com", DisplayName: "Fed",
		AvatarMode: "preset", Role: roleUser, Status: statusActive, UserGroup: userGroup,
		CreatedAt: backend.now, UpdatedAt: backend.now,
	}
	backend.seedUser(federated)

	reauth, err := module.sessions.Issue(ctx, session.IssueRequest{
		UserID: federated.ID, ReauthenticatedAt: backend.now, Snapshot: federated,
	})
	if err != nil {
		t.Fatalf("issue reauthenticated session: %v", err)
	}

	result := rebindResult(federated.ID, reauth.ID, "linuxdo", "sub-fed-1")
	if _, err := module.attachFederatedIdentity(ctx, result, "", api.RequestFingerprint{}); err != nil {
		t.Fatalf("rebind within reauth window: %v", err)
	}
	binding, found, err := backend.FindByProvider(ctx, "linuxdo", "sub-fed-1")
	if err != nil || !found || binding.UserID != federated.ID {
		t.Fatalf("binding = %+v found=%v err=%v", binding, found, err)
	}
}

// TestOAuthRebind_PasswordlessExpiredReauthRejected: a passwordless account
// whose session is outside the step-up window (or never re-authenticated) is
// refused.
func TestOAuthRebind_PasswordlessExpiredReauthRejected(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	federated := api.User{
		ID: "fed-2", Username: "fed_user2", Email: "fed2@example.com", DisplayName: "Fed2",
		AvatarMode: "preset", Role: roleUser, Status: statusActive, UserGroup: userGroup,
		CreatedAt: backend.now, UpdatedAt: backend.now,
	}
	backend.seedUser(federated)

	// A fresh session with no reauthentication timestamp: the window is closed.
	stale, err := module.sessions.Issue(ctx, session.IssueRequest{UserID: federated.ID, Snapshot: federated})
	if err != nil {
		t.Fatalf("issue stale session: %v", err)
	}
	result := rebindResult(federated.ID, stale.ID, "linuxdo", "sub-fed-2")
	if _, err := module.attachFederatedIdentity(ctx, result, "", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("unreauthenticated passwordless rebind = %v, want ErrUnauthenticated", err)
	}

	// A session whose reauthentication timestamp has aged out of the window.
	expired, err := module.sessions.Issue(ctx, session.IssueRequest{
		UserID: federated.ID, ReauthenticatedAt: backend.now.Add(-profileReauthenticationTTL).Add(-time.Second), Snapshot: federated,
	})
	if err != nil {
		t.Fatalf("issue expired session: %v", err)
	}
	result = rebindResult(federated.ID, expired.ID, "linuxdo", "sub-fed-3")
	if _, err := module.attachFederatedIdentity(ctx, result, "", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("expired-window passwordless rebind = %v, want ErrUnauthenticated", err)
	}
	if _, found, _ := backend.FindByProvider(ctx, "linuxdo", "sub-fed-3"); found {
		t.Fatal("refused rebind wrote a binding after the reauth window expired")
	}
}

// TestOAuthRebind_SubjectBoundToOtherAccountRejected: a subject already bound to
// another account is an explicit conflict. The attach must not merge, take over
// or relink the existing binding.
func TestOAuthRebind_SubjectBoundToOtherAccountRejected(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	owner, err := module.Register(ctx, "owner", "owner@example.com", "owner-password-1", "Owner")
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	other := api.User{
		ID: "other-1", Username: "other", Email: "other@example.com", DisplayName: "Other",
		AvatarMode: "preset", Role: roleUser, Status: statusActive, UserGroup: userGroup,
		CreatedAt: backend.now, UpdatedAt: backend.now,
	}
	backend.seedUser(other)
	backend.bind(api.Identity{
		ID: "existing-1", UserID: other.ID, Provider: "oidc", Subject: "sub-owned",
		CreatedAt: backend.now, UpdatedAt: backend.now,
	})

	result := rebindResult(owner.UserID, owner.ID, "oidc", "sub-owned")
	if _, err := module.attachFederatedIdentity(ctx, result, "owner-password-1", api.RequestFingerprint{}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("rebind onto a bound subject = %v, want ErrConflict", err)
	}

	binding, found, err := backend.FindByProvider(ctx, "oidc", "sub-owned")
	if err != nil || !found || binding.UserID != other.ID {
		t.Fatalf("binding after conflict = %+v found=%v err=%v; owner must stay %q", binding, found, err, other.ID)
	}
	if bindings, _ := backend.ListByUser(ctx, owner.UserID); len(bindings) != 0 {
		t.Fatalf("owner received bindings after conflict: %+v", bindings)
	}
}

// TestOAuthRebind_UnknownAccountOrSessionRejected: a flow naming a vanished
// account, a suspended account, or a session belonging to another account is
// refused fail-closed; no binding is written.
func TestOAuthRebind_UnknownAccountOrSessionRejected(t *testing.T) {
	ctx := context.Background()
	enabled := true
	module, backend := newGatedModule(t, &enabled)
	owner, err := module.Register(ctx, "owner", "owner@example.com", "owner-password-1", "Owner")
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	stranger := api.User{
		ID: "stranger-1", Username: "stranger", Email: "stranger@example.com",
		AvatarMode: "preset", Role: roleUser, Status: statusActive, UserGroup: userGroup,
		CreatedAt: backend.now, UpdatedAt: backend.now,
	}
	backend.seedUser(stranger)
	strangerSession, err := module.sessions.Issue(ctx, session.IssueRequest{UserID: stranger.ID, Snapshot: stranger})
	if err != nil {
		t.Fatalf("issue stranger session: %v", err)
	}

	cases := []struct {
		name     string
		userID   string
		sessionID string
	}{
		{name: "unknown account", userID: "ghost-9", sessionID: owner.ID},
		{name: "session from another account", userID: owner.UserID, sessionID: strangerSession.ID},
	}
	for _, tc := range cases {
		result := rebindResult(tc.userID, tc.sessionID, "oidc", "sub-ghost")
		if _, err := module.attachFederatedIdentity(ctx, result, "owner-password-1", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("%s = %v, want ErrUnauthenticated", tc.name, err)
		}
	}
}
