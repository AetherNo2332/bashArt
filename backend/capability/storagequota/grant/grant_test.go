package grant

import (
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
)

func newTestFacade(t *testing.T) *T {
	t.Helper()
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new grant facade: %v", err)
	}
	return facade
}

func TestState_FourStates(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	facade := newTestFacade(t)
	base := api.StorageGrant{UserID: "u1", Bytes: 1 << 30, StartsAt: now.Add(-time.Hour)}

	cases := []struct {
		name   string
		mutate func(*api.StorageGrant)
		want   State
	}{
		{"active permanent grant", func(g *api.StorageGrant) {}, StateActive},
		{"active expiring grant", func(g *api.StorageGrant) { g.ExpiresAt = now.Add(30 * 24 * time.Hour) }, StateActive},
		{"revoked wins over expiry", func(g *api.StorageGrant) {
			g.RevokedAt = now
			g.ExpiresAt = now.Add(-time.Hour)
		}, StateRevoked},
		{"expired", func(g *api.StorageGrant) { g.ExpiresAt = now.Add(-time.Hour) }, StateExpired},
		{"expired at the boundary", func(g *api.StorageGrant) { g.ExpiresAt = now }, StateExpired},
		{"not started", func(g *api.StorageGrant) { g.StartsAt = now.Add(time.Hour) }, StateNotStarted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := base
			tc.mutate(&g)
			if got := facade.State(g, now); got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSummary_ActiveBytesAndNextExpiry(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	facade := newTestFacade(t)

	expiringSoon := now.Add(10 * 24 * time.Hour)
	expiringLater := now.Add(30 * 24 * time.Hour)
	grants := []api.StorageGrant{
		{ID: "active-permanent", Bytes: 5 << 30, StartsAt: now.Add(-time.Hour)},
		{ID: "active-expiring-soon", Bytes: 3 << 30, StartsAt: now.Add(-time.Hour), ExpiresAt: expiringSoon},
		{ID: "active-expiring-later", Bytes: 2 << 30, StartsAt: now.Add(-time.Hour), ExpiresAt: expiringLater},
		{ID: "revoked", Bytes: 9 << 30, StartsAt: now.Add(-time.Hour), RevokedAt: now},
		{ID: "expired", Bytes: 9 << 30, StartsAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour)},
		{ID: "not-started", Bytes: 9 << 30, StartsAt: now.Add(time.Hour)},
	}

	bytes, nextExpiry := facade.Summary(grants, now)
	if want := int64(5<<30) + int64(3<<30) + int64(2<<30); bytes != want {
		t.Fatalf("purchased bytes = %d, want %d", bytes, want)
	}
	if !nextExpiry.Equal(expiringSoon) {
		t.Fatalf("next expiry = %v, want %v", nextExpiry, expiringSoon)
	}
}

func TestSummary_NoExpiringActiveGrantIsZero(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	facade := newTestFacade(t)

	grants := []api.StorageGrant{
		{ID: "permanent", Bytes: 4 << 30, StartsAt: now.Add(-time.Hour)},
		{ID: "revoked-expiring", Bytes: 1 << 30, StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), RevokedAt: now},
	}
	bytes, nextExpiry := facade.Summary(grants, now)
	if bytes != 4<<30 {
		t.Fatalf("bytes = %d, want %d", bytes, 4<<30)
	}
	if !nextExpiry.IsZero() {
		t.Fatalf("next expiry = %v, want zero", nextExpiry)
	}
}

func TestSummary_EmptyLedger(t *testing.T) {
	facade := newTestFacade(t)
	bytes, nextExpiry := facade.Summary(nil, time.Now())
	if bytes != 0 || !nextExpiry.IsZero() {
		t.Fatalf("summary = (%d, %v), want (0, zero)", bytes, nextExpiry)
	}
}
