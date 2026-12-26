package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/api/contracttest"
)

func TestIdentity_Contract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Bundle, error) {
		module, err := New(deps)
		if err != nil {
			return contracttest.Bundle{}, err
		}
		return contracttest.Bundle{
			Accounts:   module,
			Principals: module,
			Authorizer: module,
			Grants:     module,
			Directory:  module,
			Activity:   module,
			Overview:   module,
		}, nil
	})
}

// TestRegisterAndChangePassword_RejectOverlongUTF8Password is hard behavior 1:
// a 73-byte UTF-8 password is refused on BOTH the registration and the
// change-password path (they share credentials.Validate), while the 72-byte
// boundary is accepted.
func TestRegisterAndChangePassword_RejectOverlongUTF8Password(t *testing.T) {
	ctx := context.Background()
	atLimit := strings.Repeat("\u5bc6", 24)            // 24 CJK runes = 72 bytes
	overLimit := strings.Repeat("\u5bc6", 23) + "abcd" // 27 runes = 73 bytes
	if len(atLimit) != 72 || len(overLimit) != 73 {
		t.Fatalf("samples are %d and %d bytes", len(atLimit), len(overLimit))
	}
	if _, err := New(newBackend().deps()); err != nil {
		t.Fatalf("new: %v", err)
	}

	module, backend := newModuleForTest(t)
	if _, err := module.Register(ctx, "alice", "alice@example.com", overLimit, ""); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("register with a 73-byte password = %v", err)
	}
	if len(backend.users) != 0 {
		t.Fatal("a rejected registration created an account")
	}

	account, err := module.Register(ctx, "alice", "alice@example.com", atLimit, "")
	if err != nil {
		t.Fatalf("register with a 72-byte password: %v", err)
	}

	// The change-password path must enforce the same bound.
	if _, err := module.ChangePassword(ctx, account.UserID, atLimit, overLimit); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("change password to a 73-byte password = %v", err)
	}
	// The old password must still work: the rejected change wrote nothing.
	if _, err := module.Login(ctx, "alice", atLimit, api.RequestFingerprint{}); err != nil {
		t.Fatalf("old password stopped working after a rejected change: %v", err)
	}
	if _, err := module.ChangePassword(ctx, account.UserID, atLimit, strings.Repeat("a", 72)); err != nil {
		t.Fatalf("change password to the 72-byte boundary: %v", err)
	}
}

// TestChangePassword_RevokesEverySessionInOnePortCall is hard behavior 2: the
// rotation writes the account row and purges every session in a single port call,
// so both tokens issued before it stop resolving.
func TestChangePassword_RevokesEverySessionInOnePortCall(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	first, err := module.Register(ctx, "bob", "bob@example.com", "correct-horse", "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	second, err := module.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if len(backend.sessions) != 2 {
		t.Fatalf("sessions before rotation = %d", len(backend.sessions))
	}

	fresh, err := module.ChangePassword(ctx, first.UserID, "correct-horse", "different-horse")
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	if backend.revokeUpdates != 1 {
		t.Fatalf("revoking port calls = %d, want exactly 1", backend.revokeUpdates)
	}
	for name, token := range map[string]string{"first": first.Token, "second": second.Token} {
		if _, err := module.ResolveSession(ctx, token); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("%s pre-rotation session still resolves: %v", name, err)
		}
	}
	if _, err := module.ResolveSession(ctx, fresh.Token); err != nil {
		t.Fatalf("post-rotation session: %v", err)
	}
	if _, err := module.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("old password still accepted: %v", err)
	}
	if _, err := module.Login(ctx, "bob", "different-horse", api.RequestFingerprint{}); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}
}

// TestAuthorize_FailsClosed is hard behavior 3: every fail-closed case is a
// denial and the legal request passes.
func TestAuthorize_FailsClosed(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	// The first account becomes the administrator; carol is a plain user, so the
	// escalation case below is a real escalation.
	if _, err := module.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	account, err := module.Register(ctx, "carol", "carol@example.com", "correct-horse", "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	principal, err := module.ResolveSession(ctx, account.Token)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = principal.UserID
	}
	legal := api.AccessRequest{Kind: "run", Capability: "write", Owners: []string{principal.UserID}}
	if err := module.Authorize(ctx, principal, legal); err != nil {
		t.Fatalf("legal request denied: %v", err)
	}

	cases := []struct {
		name      string
		principal api.Principal
		request   api.AccessRequest
	}{
		{
			name:      "non_user_owner_kind",
			principal: withOwnerKind(principal, "system"),
			request:   legal,
		},
		{
			name:      "cross_owner_target",
			principal: principal,
			request:   api.AccessRequest{Kind: "run", Capability: "read", Owners: []string{"someone-else"}},
		},
		{
			name:      "capability_escalation",
			principal: principal,
			request:   api.AccessRequest{Kind: "run", Capability: "admin", Owners: []string{principal.UserID}},
		},
		{
			name:      "unregistered_kind",
			principal: principal,
			request:   api.AccessRequest{Kind: "billing", Capability: "read", Owners: []string{principal.UserID}},
		},
		{
			name:      "expired_principal",
			principal: withLifetime(principal, backend.now.Add(-time.Hour), backend.now.Add(-time.Second)),
			request:   legal,
		},
		{
			name:      "owner_cap_exceeded",
			principal: principal,
			request:   api.AccessRequest{Kind: "run", Capability: "read", Owners: tooMany},
		},
		{
			name:      "principal_without_capabilities",
			principal: withCapabilities(principal, nil),
			request:   legal,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := module.Authorize(ctx, tc.principal, tc.request); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
		})
	}

	// The live account status is re-read: a suspended row denies even a live
	// principal that was minted while the account was active.
	suspended := backend.users[account.UserID]
	suspended.Status = "suspended"
	backend.seedUser(suspended)
	if err := module.Authorize(ctx, principal, legal); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("suspended account authorized: %v", err)
	}
}

// TestPublicAuthUser_ReportsTheRealProvider is hard behavior 4: the projection
// comes from user_identities, for OIDC and Linux.do alike, and is empty when no
// binding exists.
func TestPublicAuthUser_ReportsTheRealProvider(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	account, err := module.Register(ctx, "dave", "dave@example.com", "correct-horse", "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	unbound, err := module.PublicAuthUser(ctx, account.UserID)
	if err != nil {
		t.Fatalf("unbound projection: %v", err)
	}
	if unbound.Provider != "" || unbound.Subject != "" {
		t.Fatalf("unbound projection fabricated an identity: %+v", unbound)
	}

	cases := []struct {
		provider string
		subject  string
	}{
		{"oidc", "oidc-subject-123"},
		{"linuxdo", "linuxdo-user-42"},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			bound, err := module.Register(ctx, "user_"+tc.provider, tc.provider+"@example.com", "correct-horse", "")
			if err != nil {
				t.Fatalf("register %s account: %v", tc.provider, err)
			}
			backend.bind(api.Identity{
				ID: "id-" + tc.provider, UserID: bound.UserID,
				Provider: tc.provider, Subject: tc.subject,
			})
			projection, err := module.PublicAuthUser(ctx, bound.UserID)
			if err != nil {
				t.Fatalf("projection: %v", err)
			}
			if projection.Provider != tc.provider {
				t.Fatalf("provider = %q, want %q", projection.Provider, tc.provider)
			}
			if projection.Subject != tc.subject {
				t.Fatalf("subject = %q, want %q", projection.Subject, tc.subject)
			}
		})
	}
}

// TestRegister_FirstAdminIsSerializedByTheStore is hard behavior 5: eight
// concurrent registrations against the same store produce exactly one
// administrator. The serialization is the conditional insert of the port, not a
// process-local mutex in the capability.
func TestRegister_FirstAdminIsSerializedByTheStore(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)

	const racers = 8
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []error
	)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := module.Register(ctx, fmt.Sprintf("racer_%d", i), fmt.Sprintf("racer%d@example.com", i), "correct-horse", "")
			mu.Lock()
			results = append(results, err)
			mu.Unlock()
		}(i)
	}
	close(start)
	wg.Wait()

	if admins := backend.adminCount(); admins != 1 {
		t.Fatalf("admins = %d, want exactly 1", admins)
	}
	for _, err := range results {
		if err != nil {
			t.Fatalf("concurrent registration failed: %v", err)
		}
	}
	if len(backend.users) != racers {
		t.Fatalf("accounts = %d, want %d", len(backend.users), racers)
	}
	users := 0
	for _, user := range backend.users {
		if user.Role == "user" {
			users++
		}
	}
	if users != racers-1 {
		t.Fatalf("plain users = %d, want %d", users, racers-1)
	}
}

func withOwnerKind(principal api.Principal, kind string) api.Principal {
	principal.OwnerKind = kind
	return principal
}

func withLifetime(principal api.Principal, issued, expires time.Time) api.Principal {
	principal.IssuedAt = issued
	principal.ExpiresAt = expires
	return principal
}

func withCapabilities(principal api.Principal, capabilities []api.Capability) api.Principal {
	principal.Capabilities = capabilities
	return principal
}
