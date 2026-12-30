// Package contracttest exercises the storagequota public contract against an
// in-memory Store port. The consumer wires its real module through Run and
// drives the positive and decisive negative cases; no database, HTTP or clock
// wall time appears here.
package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
)

// Contract is the combined capability surface the contract suite exercises.
type Contract interface {
	api.QuotaReader
	api.GrantReader
	api.GrantAdmin
	api.ReservationBooker
}

// MemoryStore is the in-memory persistence fake for the contract suite.
type MemoryStore struct {
	Grants       []api.StorageGrant
	Reservations map[string]api.Reservation
	Used         map[string]int64
	OverSince    map[string]time.Time
	RefKeys      map[string]string
	Now          time.Time
}

// NewMemoryStore returns an empty store pinned to a fixed clock.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		Reservations: map[string]api.Reservation{},
		Used:         map[string]int64{},
		OverSince:    map[string]time.Time{},
		RefKeys:      map[string]string{},
		Now:          time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
	}
}

// fakeExclusion is the in-memory UsageExclusion test double.
type fakeExclusion struct{ bytes int64 }

func (f fakeExclusion) UserScopeBoundBytes(context.Context, string) (int64, error) {
	return f.bytes, nil
}

func key(userID, uploadKey string) string { return userID + "|" + uploadKey }

func (m *MemoryStore) activeGrantBytes(userID string, now time.Time) int64 {
	var total int64
	for _, g := range m.Grants {
		if g.UserID != userID || g.RevokedAt.IsZero() == false {
			continue
		}
		if !g.StartsAt.IsZero() && g.StartsAt.After(now) {
			continue
		}
		if !g.ExpiresAt.IsZero() && !g.ExpiresAt.After(now) {
			continue
		}
		total += g.Bytes
	}
	return total
}

// InsertReservation implements api.Store.
func (m *MemoryStore) InsertReservation(_ context.Context, r api.Reservation) error {
	k := key(r.UserID, r.UploadKey)
	if _, ok := m.Reservations[k]; ok {
		return api.ErrInvalidInput
	}
	m.Reservations[k] = r
	return nil
}

// Reservation implements api.Store.
func (m *MemoryStore) Reservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	r, ok := m.Reservations[key(userID, uploadKey)]
	if !ok {
		return api.Reservation{}, api.ErrNotFound
	}
	return r, nil
}

// ReleaseReservation implements api.Store.
func (m *MemoryStore) ReleaseReservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	k := key(userID, uploadKey)
	r, ok := m.Reservations[k]
	if !ok {
		return api.Reservation{}, api.ErrNotFound
	}
	delete(m.Reservations, k)
	return r, nil
}

// Usage implements api.Store.
func (m *MemoryStore) Usage(_ context.Context, _, _ string, now time.Time) (reserved, daily int64, err error) {
	for _, r := range m.Reservations {
		if now.Before(r.ExpiresAt) {
			reserved += r.Size
			daily += r.Size
		}
	}
	return reserved, daily, nil
}

// State implements api.Store.
func (m *MemoryStore) State(_ context.Context, userID string) (used, granted int64, overSince time.Time, err error) {
	return m.Used[userID], m.activeGrantBytes(userID, m.Now), m.OverSince[userID], nil
}

// ListGrants implements api.Store.
func (m *MemoryStore) ListGrants(_ context.Context, userID string) ([]api.StorageGrant, error) {
	out := []api.StorageGrant{}
	for _, g := range m.Grants {
		if g.UserID == userID {
			out = append(out, g)
		}
	}
	return out, nil
}

// InsertGrant implements api.Store.
func (m *MemoryStore) InsertGrant(_ context.Context, g api.StorageGrant) error {
	if g.ReferenceKey != "" {
		if _, ok := m.RefKeys[g.ReferenceKey]; ok {
			return api.ErrGrantReferenceKeyTaken
		}
		m.RefKeys[g.ReferenceKey] = g.ID
	}
	m.Grants = append(m.Grants, g)
	if m.Used[g.UserID] <= api.DefaultBaseBytes+m.activeGrantBytes(g.UserID, g.CreatedAt) {
		delete(m.OverSince, g.UserID)
	}
	return nil
}

// RevokeGrant implements api.Store.
func (m *MemoryStore) RevokeGrant(_ context.Context, userID, grantID, revokedBy, reason string, now time.Time) error {
	for i := range m.Grants {
		g := &m.Grants[i]
		if g.ID != grantID {
			continue
		}
		if g.UserID != userID {
			return api.ErrNotFound
		}
		if !g.RevokedAt.IsZero() {
			return nil
		}
		g.RevokedAt = now
		g.RevokedBy = revokedBy
		g.RevokeReason = reason
		return nil
	}
	return api.ErrNotFound
}

// RevokeGrantByReference implements api.Store.
func (m *MemoryStore) RevokeGrantByReference(_ context.Context, referenceKey, revokedBy, reason string, now time.Time) error {
	for i := range m.Grants {
		g := &m.Grants[i]
		if g.ReferenceKey != referenceKey {
			continue
		}
		if g.Source != api.GrantSourcePayment {
			return api.ErrInvalidInput
		}
		if !g.RevokedAt.IsZero() {
			return nil
		}
		g.RevokedAt = now
		g.RevokedBy = revokedBy
		g.RevokeReason = reason
		return nil
	}
	return api.ErrNotFound
}

// CommitUsage implements api.Store.
func (m *MemoryStore) CommitUsage(_ context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	m.Used[userID] += size
	effective := api.DefaultBaseBytes + m.activeGrantBytes(userID, now)
	if m.Used[userID] > effective {
		if _, ok := m.OverSince[userID]; !ok {
			m.OverSince[userID] = now
		}
	}
	return m.OverSince[userID], nil
}

// ReclaimUsage implements api.Store.
func (m *MemoryStore) ReclaimUsage(_ context.Context, userID string, size int64, now time.Time) error {
	m.Used[userID] -= size
	if m.Used[userID] < 0 {
		m.Used[userID] = 0
	}
	if m.Used[userID] <= api.DefaultBaseBytes+m.activeGrantBytes(userID, now) {
		delete(m.OverSince, userID)
	}
	return nil
}

// Deps is the contract's dependency statement alias for the Run caller.
type Deps = api.Deps

// Run exercises the public storagequota contract with positive and decisive
// negative cases. The caller supplies its module constructor, for example:
//
//	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Contract, error) {
//		return storagequota.New(deps)
//	})
func Run(t *testing.T, newModule func(Deps) (Contract, error)) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	fixture := func() (*MemoryStore, Contract) {
		t.Helper()
		store := NewMemoryStore()
		mod, err := newModule(Deps{
			Store: store,
			Now:   func() time.Time { return store.Now },
			NewID: func() (string, error) { return "grant-id", nil },
		})
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		return store, mod
	}

	t.Run("grants_stack_and_effective_capacity", func(t *testing.T) {
		_, mod := fixture()
		g1, err := mod.IssueGrant(ctx, api.IssueGrantRequest{UserID: "u1", Bytes: 5 << 30, DurationDays: 0, CreatedBy: "admin"})
		if err != nil {
			t.Fatalf("issue grant 1: %v", err)
		}
		if _, err := mod.IssueGrant(ctx, api.IssueGrantRequest{UserID: "u1", Bytes: 3 << 30, DurationDays: 30, CreatedBy: "admin"}); err != nil {
			t.Fatalf("issue grant 2: %v", err)
		}
		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		want := api.DefaultBaseBytes + 5<<30 + 3<<30
		if status.EffectiveBytes != want {
			t.Fatalf("effective = %d, want %d", status.EffectiveBytes, want)
		}
		grants, err := mod.ListMyGrants(ctx, "u1")
		if err != nil {
			t.Fatalf("list grants: %v", err)
		}
		if len(grants) != 2 || grants[0].ID != g1.ID {
			t.Fatalf("grants = %+v", grants)
		}
	})

	t.Run("expired_and_not_started_grants_excluded", func(t *testing.T) {
		store, mod := fixture()
		// Expired grant.
		// Expired grant.
		expired := api.StorageGrant{ID: "g-exp", UserID: "u1", Bytes: 10 << 30, DurationDays: 1,
			StartsAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour), CreatedAt: now}
		store.Grants = append(store.Grants, expired)
		// Not-yet-started grant.
		future := api.StorageGrant{ID: "g-fut", UserID: "u1", Bytes: 10 << 30, DurationDays: 30,
			StartsAt: now.Add(time.Hour), CreatedAt: now}
		store.Grants = append(store.Grants, future)

		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.EffectiveBytes != api.DefaultBaseBytes {
			t.Fatalf("effective = %d, want base %d", status.EffectiveBytes, api.DefaultBaseBytes)
		}
	})

	t.Run("overview_projects_status_and_active_grant_summary", func(t *testing.T) {
		store, mod := fixture()
		// Permanent active grant: 5 GiB.
		if _, err := mod.IssueGrant(ctx, api.IssueGrantRequest{
			UserID: "u1", Bytes: 5 << 30, DurationDays: 0, CreatedBy: "admin",
		}); err != nil {
			t.Fatalf("issue permanent grant: %v", err)
		}
		// Expiring active grant: 3 GiB, 30 days.
		expiring, err := mod.IssueGrant(ctx, api.IssueGrantRequest{
			UserID: "u1", Bytes: 3 << 30, DurationDays: 30, CreatedBy: "admin",
		})
		if err != nil {
			t.Fatalf("issue expiring grant: %v", err)
		}
		// Excluded rows: expired and not-yet-started, plus a revoked row.
		store.Grants = append(store.Grants,
			api.StorageGrant{ID: "g-exp", UserID: "u1", Bytes: 9 << 30,
				StartsAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour), CreatedAt: now},
			api.StorageGrant{ID: "g-fut", UserID: "u1", Bytes: 9 << 30,
				StartsAt: now.Add(time.Hour), CreatedAt: now},
			api.StorageGrant{ID: "g-rev", UserID: "u1", Bytes: 9 << 30,
				StartsAt: now.Add(-time.Hour), RevokedAt: now, CreatedAt: now},
		)

		ov, err := mod.StorageOverview(ctx, "u1")
		if err != nil {
			t.Fatalf("overview: %v", err)
		}
		if want := int64(5<<30) + int64(3<<30); ov.PurchasedBytes != want {
			t.Fatalf("purchased bytes = %d, want %d", ov.PurchasedBytes, want)
		}
		if !ov.NextExpiresAt.Equal(expiring.ExpiresAt) {
			t.Fatalf("next expiry = %v, want %v", ov.NextExpiresAt, expiring.ExpiresAt)
		}
		// Healthy account: the clock-derived facts stay at their zero value.
		if ov.OverLimit || ov.GraceExpired || ov.ReadOnly || !ov.OverLimitSince.IsZero() {
			t.Fatalf("overview status = %+v, want healthy", ov)
		}
		if len(ov.Grants) != 5 {
			t.Fatalf("grants = %d, want 5 retained rows", len(ov.Grants))
		}
	})

	t.Run("grant_four_states_count_only_active", func(t *testing.T) {
		store, mod := fixture()
		// Active expiring grant: the only row counted toward the summary and the
		// effective capacity.
		active := api.StorageGrant{ID: "g-active", UserID: "u1", Bytes: 4 << 30,
			StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(20 * 24 * time.Hour), CreatedAt: now}
		expired := api.StorageGrant{ID: "g-exp", UserID: "u1", Bytes: 8 << 30,
			StartsAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour), CreatedAt: now}
		future := api.StorageGrant{ID: "g-fut", UserID: "u1", Bytes: 8 << 30,
			StartsAt: now.Add(time.Hour), CreatedAt: now}
		revoked := api.StorageGrant{ID: "g-rev", UserID: "u1", Bytes: 8 << 30,
			StartsAt: now.Add(-time.Hour), RevokedAt: now, CreatedAt: now}
		store.Grants = append(store.Grants, active, expired, future, revoked)

		st, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if want := api.DefaultBaseBytes + 4<<30; st.EffectiveBytes != want {
			t.Fatalf("effective = %d, want %d (active row only)", st.EffectiveBytes, want)
		}

		ov, err := mod.StorageOverview(ctx, "u1")
		if err != nil {
			t.Fatalf("overview: %v", err)
		}
		if ov.PurchasedBytes != 4<<30 {
			t.Fatalf("purchased = %d, want 4 GiB active only", ov.PurchasedBytes)
		}
		if !ov.NextExpiresAt.Equal(active.ExpiresAt) {
			t.Fatalf("next expiry = %v, want %v", ov.NextExpiresAt, active.ExpiresAt)
		}
	})

	t.Run("overview_over_limit_state_follows_status", func(t *testing.T) {
		store, mod := fixture()
		// Seed an over-limit state past the built-in 7-day grace window.
		store.Used["u1"] = api.DefaultBaseBytes + 1<<30
		store.OverSince["u1"] = store.Now.Add(-api.StorageOverLimitGracePeriod).Add(-time.Minute)

		ov, err := mod.StorageOverview(ctx, "u1")
		if err != nil {
			t.Fatalf("overview: %v", err)
		}
		if !ov.OverLimit || !ov.GraceExpired || !ov.ReadOnly {
			t.Fatalf("overview = %+v, want over-limit read-only", ov)
		}
		if ov.OverLimitSince.IsZero() {
			t.Fatal("over_limit_since should be projected")
		}
	})

	t.Run("used_bytes_net_of_user_scope_bound_exclusion", func(t *testing.T) {
		store := NewMemoryStore()
		store.Used["u1"] = 1000 // gross committed
		mod, err := newModule(Deps{
			Store:     store,
			Now:       func() time.Time { return store.Now },
			Exclusion: fakeExclusion{bytes: 300}, // ready bytes bound to a user-scope OSS location
		})
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		st, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if st.UsedBytes != 700 {
			t.Fatalf("net used = %d, want 700 (gross 1000 minus excluded 300)", st.UsedBytes)
		}
	})

	t.Run("revoke_is_idempotent_and_refuses_foreign_row", func(t *testing.T) {
		_, mod := fixture()
		g, err := mod.IssueGrant(ctx, api.IssueGrantRequest{UserID: "u1", Bytes: 1 << 30, CreatedBy: "admin"})
		if err != nil {
			t.Fatalf("issue grant: %v", err)
		}
		if err := mod.RevokeGrant(ctx, "u1", g.ID, "admin", "reclaimed"); err != nil {
			t.Fatalf("revoke: %v", err)
		}
		// Already revoked: no-op, no error.
		if err := mod.RevokeGrant(ctx, "u1", g.ID, "admin", "reclaimed again"); err != nil {
			t.Fatalf("revoke again: %v", err)
		}
		// Foreign owner: not found.
		if err := mod.RevokeGrant(ctx, "u2", g.ID, "admin", "x"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign revoke = %v, want ErrNotFound", err)
		}
	})

	t.Run("revoke_by_reference_reclaims_payment_grant_idempotently", func(t *testing.T) {
		_, mod := fixture()
		grant, err := mod.IssueGrant(ctx, api.IssueGrantRequest{
			UserID:         "u1",
			Source:         api.GrantSourcePayment,
			PaymentOrderID: "order-1",
			Bytes:          2 << 30,
			ReferenceKey:   "payment:order-1",
			CreatedBy:      "payment",
		})
		if err != nil {
			t.Fatalf("issue payment grant: %v", err)
		}
		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if want := api.DefaultBaseBytes + 2<<30; status.EffectiveBytes != want {
			t.Fatalf("effective = %d, want %d", status.EffectiveBytes, want)
		}

		if err := mod.RevokeGrantByReference(ctx, "payment:order-1", "payment", "refund"); err != nil {
			t.Fatalf("revoke by reference: %v", err)
		}
		// Repeat against the same key: idempotent no-op.
		if err := mod.RevokeGrantByReference(ctx, "payment:order-1", "payment", "refund again"); err != nil {
			t.Fatalf("revoke again: %v", err)
		}
		status, _ = mod.Status(ctx, "u1")
		if status.EffectiveBytes != api.DefaultBaseBytes {
			t.Fatalf("effective after revoke = %d, want base %d", status.EffectiveBytes, api.DefaultBaseBytes)
		}
		// The row is retained, not deleted.
		grants, err := mod.ListMyGrants(ctx, "u1")
		if err != nil {
			t.Fatalf("list grants: %v", err)
		}
		if len(grants) != 1 || grants[0].ID != grant.ID || grants[0].RevokedAt.IsZero() {
			t.Fatalf("grants = %+v, want the retained revoked row", grants)
		}

		// Unknown reference key: not found.
		if err := mod.RevokeGrantByReference(ctx, "payment:missing", "payment", "x"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("unknown reference = %v, want ErrNotFound", err)
		}
	})

	t.Run("revoke_by_reference_refuses_admin_sourced_row", func(t *testing.T) {
		_, mod := fixture()
		if _, err := mod.IssueGrant(ctx, api.IssueGrantRequest{
			UserID:       "u1",
			Bytes:        1 << 30,
			ReferenceKey: "manual-key",
			CreatedBy:    "admin",
		}); err != nil {
			t.Fatalf("issue admin grant: %v", err)
		}
		if err := mod.RevokeGrantByReference(ctx, "manual-key", "payment", "x"); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("admin-source revoke = %v, want ErrInvalidInput", err)
		}
	})

	t.Run("revoke_by_reference_marks_expired_payment_grant_retained", func(t *testing.T) {
		store, mod := fixture()
		expired := api.StorageGrant{
			ID:             "g-exp-ref",
			UserID:         "u1",
			Source:         api.GrantSourcePayment,
			PaymentOrderID: "order-9",
			Bytes:          10 << 30,
			DurationDays:   1,
			StartsAt:       now.Add(-48 * time.Hour),
			ExpiresAt:      now.Add(-time.Hour),
			ReferenceKey:   "payment:order-9",
			CreatedAt:      now,
		}
		store.Grants = append(store.Grants, expired)
		// Already excluded from the effective capacity by expiry.
		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.EffectiveBytes != api.DefaultBaseBytes {
			t.Fatalf("effective before revoke = %d, want base %d", status.EffectiveBytes, api.DefaultBaseBytes)
		}
		if err := mod.RevokeGrantByReference(ctx, "payment:order-9", "payment", "late refund"); err != nil {
			t.Fatalf("revoke expired: %v", err)
		}
		grants, _ := mod.ListMyGrants(ctx, "u1")
		if len(grants) != 1 || grants[0].RevokedAt.IsZero() || grants[0].RevokeReason == "" {
			t.Fatalf("grants = %+v, want retained revoked expired row", grants)
		}
	})

	t.Run("duplicate_reference_key_refused", func(t *testing.T) {
		_, mod := fixture()
		req := api.IssueGrantRequest{UserID: "u1", Bytes: 1 << 30, ReferenceKey: "order-123", CreatedBy: "admin"}
		if _, err := mod.IssueGrant(ctx, req); err != nil {
			t.Fatalf("first issuance: %v", err)
		}
		if _, err := mod.IssueGrant(ctx, req); !errors.Is(err, api.ErrGrantReferenceKeyTaken) {
			t.Fatalf("duplicate = %v, want ErrGrantReferenceKeyTaken", err)
		}
	})

	t.Run("reserve_commit_release_lifecycle", func(t *testing.T) {
		_, mod := fixture()
		res, err := mod.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "up-1", SizeBytes: 1024})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if res.Size != 1024 {
			t.Fatalf("reservation = %+v", res)
		}
		if err := mod.CommitUpload(ctx, "u1", "up-1", 1024); err != nil {
			t.Fatalf("commit: %v", err)
		}
		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.UsedBytes != 1024 {
			t.Fatalf("used = %d, want 1024", status.UsedBytes)
		}
		// Cancelled upload releases its promise without touching used.
		if _, err := mod.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "up-2", SizeBytes: 512}); err != nil {
			t.Fatalf("reserve 2: %v", err)
		}
		if err := mod.ReleaseUpload(ctx, "u1", "up-2"); err != nil {
			t.Fatalf("release: %v", err)
		}
		status, _ = mod.Status(ctx, "u1")
		if status.ReservedBytes != 0 {
			t.Fatalf("reserved = %d, want 0", status.ReservedBytes)
		}
	})

	t.Run("grace_expired_is_read_only_and_reclaim_clears_clock", func(t *testing.T) {
		store, mod := fixture()
		// Seed an over-limit state past the grace window.
		store.Used["u1"] = api.DefaultBaseBytes + 1<<30
		store.OverSince["u1"] = store.Now.Add(-api.StorageOverLimitGracePeriod).Add(-time.Minute)

		status, err := mod.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if !status.ReadOnly || !status.GraceExpired {
			t.Fatalf("status = %+v, want read-only", status)
		}
		// A new upload is refused once the grace window has expired.
		if _, err := mod.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "up-9", SizeBytes: 10}); !errors.Is(err, api.ErrOverLimit) {
			t.Fatalf("admission = %v, want ErrOverLimit", err)
		}
		// Reclaim enough to get back inside the grant: the clock clears.
		if err := mod.ReclaimUsed(ctx, "u1", 1<<30); err != nil {
			t.Fatalf("reclaim: %v", err)
		}
		status, _ = mod.Status(ctx, "u1")
		if status.ReadOnly || status.OverLimit {
			t.Fatalf("status after reclaim = %+v, want healthy", status)
		}
	})
}
