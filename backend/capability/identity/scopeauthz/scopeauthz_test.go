package scopeauthz

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/principal"
)

type fixedUsers struct {
	user api.User
	err  error
}

func (f fixedUsers) UserByID(_ context.Context, userID string) (api.User, error) {
	if f.err != nil {
		return api.User{}, f.err
	}
	if f.user.ID != userID {
		return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return f.user, nil
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func newAuthorizer(t *testing.T, status string) *T {
	t.Helper()
	authz, err := New(Deps{
		Kinds: []string{"run", "asset"},
		Now:   func() time.Time { return now },
		Users: fixedUsers{user: api.User{ID: "u1", Status: status}},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return authz
}

func activePrincipal() api.Principal {
	return api.Principal{
		UserID:       "u1",
		OwnerKind:    principal.OwnerKind,
		Actor:        "user",
		Role:         "user",
		Status:       "active",
		Capabilities: []api.Capability{principal.CapRead, principal.CapWrite},
		IssuedAt:     now.Add(-time.Minute),
		ExpiresAt:    now.Add(4 * time.Minute),
	}
}

func TestAuthorize_AllowsTheLegalRequest(t *testing.T) {
	authz := newAuthorizer(t, "active")
	err := authz.Authorize(context.Background(), activePrincipal(),
		api.AccessRequest{Kind: "run", Capability: principal.CapWrite, Owners: []string{"u1"}})
	if err != nil {
		t.Fatalf("legal request denied: %v", err)
	}
}

func TestAuthorize_FailsClosed(t *testing.T) {
	authz := newAuthorizer(t, "active")
	cases := []struct {
		name    string
		mutate  func(*api.Principal)
		request api.AccessRequest
	}{
		{"cross_owner_target", nil, api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u2"}}},
		{"unregistered_kind", nil, api.AccessRequest{Kind: "billing", Capability: principal.CapRead, Owners: []string{"u1"}}},
		{"capability_escalation", nil, api.AccessRequest{Kind: "run", Capability: principal.CapAdmin, Owners: []string{"u1"}}},
		{"expired_principal", func(p *api.Principal) {
			p.IssuedAt = now.Add(-time.Hour)
			p.ExpiresAt = now.Add(-time.Second)
		}, api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := activePrincipal()
			if tc.mutate != nil {
				tc.mutate(&p)
			}
			if err := authz.Authorize(context.Background(), p, tc.request); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
		})
	}
}

func TestAuthorize_RechecksLiveAccountStatus(t *testing.T) {
	authz := newAuthorizer(t, "suspended")
	err := authz.Authorize(context.Background(), activePrincipal(),
		api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}})
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("suspended account authorized: %v", err)
	}
}

func TestAuthorize_DeniesWhenStatusCannotBeRead(t *testing.T) {
	authz, err := New(Deps{
		Kinds: []string{"run"},
		Now:   func() time.Time { return now },
		Users: fixedUsers{err: errors.New("store down")},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	err = authz.Authorize(context.Background(), activePrincipal(),
		api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}})
	if err == nil {
		t.Fatal("unverifiable account was authorized")
	}
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("store failure = %v, want ErrUnavailable", err)
	}
	if errors.Is(err, api.ErrUnauthenticated) || errors.Is(err, api.ErrDenied) {
		t.Fatalf("store failure was reported as an account/permission refusal: %v", err)
	}
}

// The live re-read distinguishes a missing account (unauthenticated) from a
// persistence failure (unavailable): neither authorizes, but only the former is
// an authentication answer.
func TestAuthorize_MissingAccountIsUnauthenticated(t *testing.T) {
	authz, err := New(Deps{
		Kinds: []string{"run"},
		Now:   func() time.Time { return now },
		Users: fixedUsers{user: api.User{ID: "someone-else", Status: "active"}},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	err = authz.Authorize(context.Background(), activePrincipal(),
		api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}})
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account = %v, want ErrUnauthenticated", err)
	}
	if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("missing account reported as unavailable: %v", err)
	}
}

func TestNew_RejectsMissingPortAndOverlongTTL(t *testing.T) {
	if _, err := New(Deps{Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing users port accepted: %v", err)
	}
	if _, err := New(Deps{Users: fixedUsers{}, TTL: DecisionTTL + time.Second}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("over-long decision TTL accepted: %v", err)
	}
}
