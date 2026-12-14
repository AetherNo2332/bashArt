package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/principal"
)

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func basePrincipal() api.Principal {
	return api.Principal{
		UserID:       "u1",
		SessionID:    "s1",
		OwnerKind:    principal.OwnerKind,
		Actor:        "user",
		Role:         "user",
		Status:       StatusActive,
		Capabilities: []api.Capability{principal.CapRead, principal.CapWrite},
		IssuedAt:     now.Add(-time.Minute),
		ExpiresAt:    now.Add(4 * time.Minute),
	}
}

func baseConfig() Config {
	return Config{Kinds: []string{"run", "asset"}, MaxOwners: 100, TTL: 5 * time.Minute, Now: now}
}

func TestDecide_AllowsTheNarrowLegalRequest(t *testing.T) {
	err := Decide(basePrincipal(), api.AccessRequest{Kind: "run", Capability: principal.CapWrite, Owners: []string{"u1"}}, baseConfig())
	if err != nil {
		t.Fatalf("legal request denied: %v", err)
	}
}

func TestDecide_FailsClosedOnEveryRule(t *testing.T) {
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = "u1"
	}
	otherOwner := []string{"u1", "u2"}

	cases := []struct {
		name     string
		mutateP  func(*api.Principal)
		request  api.AccessRequest
		mutateC  func(*Config)
		wantSent error
	}{
		{
			name:     "non_user_owner_kind",
			mutateP:  func(p *api.Principal) { p.OwnerKind = "system" },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "cross_owner_target",
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: otherOwner},
			wantSent: api.ErrDenied,
		},
		{
			name:     "capability_escalation",
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapManage, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "unregistered_kind",
			request:  api.AccessRequest{Kind: "canvas", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "expired_principal",
			mutateP:  func(p *api.Principal) { p.IssuedAt = now.Add(-time.Hour); p.ExpiresAt = now.Add(-time.Second) },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "lifetime_beyond_cap",
			mutateP:  func(p *api.Principal) { p.ExpiresAt = now.Add(10 * time.Minute) },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "owner_cap_exceeded",
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: tooMany},
			wantSent: api.ErrDenied,
		},
		{
			name:     "empty_owner_list",
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead},
			wantSent: api.ErrDenied,
		},
		{
			name:     "unknown_actor",
			mutateP:  func(p *api.Principal) { p.Actor = "root" },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "suspended_account",
			mutateP:  func(p *api.Principal) { p.Status = "suspended" },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "unknown_capability",
			request:  api.AccessRequest{Kind: "run", Capability: api.Capability("sudo"), Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "no_user_id",
			mutateP:  func(p *api.Principal) { p.UserID = "" },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{""}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "no_capabilities",
			mutateP:  func(p *api.Principal) { p.Capabilities = nil },
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			wantSent: api.ErrDenied,
		},
		{
			name:     "empty_allowlist_denies_everything",
			request:  api.AccessRequest{Kind: "run", Capability: principal.CapRead, Owners: []string{"u1"}},
			mutateC:  func(c *Config) { c.Kinds = nil },
			wantSent: api.ErrDenied,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := basePrincipal()
			if tc.mutateP != nil {
				tc.mutateP(&p)
			}
			cfg := baseConfig()
			if tc.mutateC != nil {
				tc.mutateC(&cfg)
			}
			err := Decide(p, tc.request, cfg)
			if !errors.Is(err, tc.wantSent) {
				t.Fatalf("want %v, got %v", tc.wantSent, err)
			}
		})
	}
}

func TestRank_IsAStrictLadder(t *testing.T) {
	if !(Rank(principal.CapRead) < Rank(principal.CapWrite) &&
		Rank(principal.CapWrite) < Rank(principal.CapManage) &&
		Rank(principal.CapManage) < Rank(principal.CapAdmin)) {
		t.Fatalf("ladder is not strictly ordered: %d %d %d %d",
			Rank(principal.CapRead), Rank(principal.CapWrite), Rank(principal.CapManage), Rank(principal.CapAdmin))
	}
	if Rank(api.Capability("read ")) != 0 {
		t.Fatal("unknown capability ranked")
	}
}
