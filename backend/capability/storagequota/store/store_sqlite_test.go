package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"database/sql"
	_ "modernc.org/sqlite"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

type fixture struct {
	t    *testing.T
	db   *sql.DB
	store *store.S
	now  time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	st, err := store.New(store.Deps{DB: handle, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return &fixture{t: t, db: db, store: st, now: now}
}

func (fx *fixture) grant(userID string, bytes int64, startsAt, expiresAt time.Time, refKey string) api.StorageGrant {
	fx.t.Helper()
	g := api.StorageGrant{
		ID:           "g-" + userID + "-" + refKey,
		UserID:       userID,
		Source:       api.GrantSourceAdmin,
		Bytes:        bytes,
		StartsAt:     startsAt,
		ExpiresAt:    expiresAt,
		ReferenceKey: refKey,
		CreatedBy:    "test",
		CreatedAt:    fx.now,
	}
	if g.StartsAt.IsZero() {
		g.StartsAt = fx.now
	}
	return g
}

func TestGrants_StackActiveAndExcluded(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	g1 := fx.grant("u1", 5<<30, fx.now, time.Time{}, "p1")
	if err := fx.store.InsertGrant(ctx, g1); err != nil {
		t.Fatalf("insert g1: %v", err)
	}
	g2 := fx.grant("u1", 3<<30, fx.now, fx.now.Add(30*24*time.Hour), "p2")
	if err := fx.store.InsertGrant(ctx, g2); err != nil {
		t.Fatalf("insert g2: %v", err)
	}
	// Expired and not-yet-started rows must not count.
	expired := fx.grant("u1", 10<<30, fx.now.Add(-48*time.Hour), fx.now.Add(-time.Hour), "exp")
	if err := fx.store.InsertGrant(ctx, expired); err != nil {
		t.Fatalf("insert expired: %v", err)
	}
	future := fx.grant("u1", 10<<30, fx.now.Add(time.Hour), time.Time{}, "fut")
	if err := fx.store.InsertGrant(ctx, future); err != nil {
		t.Fatalf("insert future: %v", err)
	}

	_, granted, _, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	want := int64(5<<30) + int64(3<<30)
	if granted != want {
		t.Fatalf("granted = %d, want %d", granted, want)
	}

	grants, err := fx.store.ListGrants(ctx, "u1")
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(grants) != 4 {
		t.Fatalf("grants = %d, want 4", len(grants))
	}
}

func TestRevoke_IdempotentAndForeignNotFound(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	g := fx.grant("u1", 1<<30, fx.now, time.Time{}, "r1")
	if err := fx.store.InsertGrant(ctx, g); err != nil {
		t.Fatalf("insert grant: %v", err)
	}
	if err := fx.store.RevokeGrant(ctx, "u1", g.ID, "admin", "reclaimed", fx.now); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	// Already revoked: idempotent no-op.
	if err := fx.store.RevokeGrant(ctx, "u1", g.ID, "admin", "again", fx.now); err != nil {
		t.Fatalf("revoke again: %v", err)
	}
	// Foreign owner: not found.
	if err := fx.store.RevokeGrant(ctx, "u2", g.ID, "admin", "x", fx.now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign revoke = %v, want ErrNotFound", err)
	}
	_, granted, _, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if granted != 0 {
		t.Fatalf("granted after revoke = %d, want 0", granted)
	}
}

func TestRevokeGrantByReference(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	payment := fx.grant("u1", 2<<30, fx.now, time.Time{}, "payment:order-1")
	payment.Source = api.GrantSourcePayment
	payment.PaymentOrderID = "order-1"
	if err := fx.store.InsertGrant(ctx, payment); err != nil {
		t.Fatalf("insert payment grant: %v", err)
	}
	// An admin-sourced row that happens to carry a reference key must not be
	// reclaimed through the payment seam.
	admin := fx.grant("u1", 1<<30, fx.now, time.Time{}, "admin-1")
	if err := fx.store.InsertGrant(ctx, admin); err != nil {
		t.Fatalf("insert admin grant: %v", err)
	}

	if err := fx.store.RevokeGrantByReference(ctx, "payment:order-1", "payment", "refund", fx.now); err != nil {
		t.Fatalf("revoke by reference: %v", err)
	}
	// Repeat: idempotent no-op.
	if err := fx.store.RevokeGrantByReference(ctx, "payment:order-1", "payment", "again", fx.now); err != nil {
		t.Fatalf("revoke again: %v", err)
	}
	// Unknown reference key: not found.
	if err := fx.store.RevokeGrantByReference(ctx, "payment:missing", "payment", "x", fx.now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown reference = %v, want ErrNotFound", err)
	}
	// Non-payment source: refused.
	if err := fx.store.RevokeGrantByReference(ctx, "admin-1", "payment", "x", fx.now); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("admin-source revoke = %v, want ErrInvalidInput", err)
	}

	_, granted, _, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if granted != 1<<30 {
		t.Fatalf("granted after revoke = %d, want the admin row 1 GB", granted)
	}
	// The revoked row is retained, not deleted.
	grants, err := fx.store.ListGrants(ctx, "u1")
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(grants) != 2 {
		t.Fatalf("grants = %d, want 2 retained rows", len(grants))
	}
	var revoked api.StorageGrant
	for _, g := range grants {
		if g.ReferenceKey == "payment:order-1" {
			revoked = g
		}
	}
	if revoked.RevokedAt.IsZero() || revoked.RevokedBy != "payment" || revoked.RevokeReason != "refund" {
		t.Fatalf("revoked payment row = %+v", revoked)
	}
}

func TestRevokeGrantByReference_MarksExpiredPaymentGrantRetained(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	expired := fx.grant("u1", 10<<30, fx.now.Add(-48*time.Hour), fx.now.Add(-time.Hour), "payment:order-9")
	expired.Source = api.GrantSourcePayment
	expired.PaymentOrderID = "order-9"
	if err := fx.store.InsertGrant(ctx, expired); err != nil {
		t.Fatalf("insert expired grant: %v", err)
	}
	// Already excluded by expiry; the reclaim still records the revocation.
	if err := fx.store.RevokeGrantByReference(ctx, "payment:order-9", "payment", "late refund", fx.now); err != nil {
		t.Fatalf("revoke expired: %v", err)
	}
	grants, err := fx.store.ListGrants(ctx, "u1")
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(grants) != 1 || grants[0].RevokedAt.IsZero() || grants[0].RevokeReason == "" {
		t.Fatalf("grants = %+v, want retained revoked expired row", grants)
	}
	_, granted, _, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if granted != 0 {
		t.Fatalf("granted = %d, want 0 (expired row excluded)", granted)
	}
}

func TestReferenceKeyUniqueAndEmptyRepeated(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	first := fx.grant("u1", 1<<30, fx.now, time.Time{}, "order-1")
	if err := fx.store.InsertGrant(ctx, first); err != nil {
		t.Fatalf("first issuance: %v", err)
	}
	duplicate := fx.grant("u2", 1<<30, fx.now, time.Time{}, "order-1")
	if err := fx.store.InsertGrant(ctx, duplicate); !errors.Is(err, api.ErrGrantReferenceKeyTaken) {
		t.Fatalf("duplicate = %v, want ErrGrantReferenceKeyTaken", err)
	}
	// Empty reference keys are not idempotency keys: repeats are allowed.
	empty1 := fx.grant("u1", 1<<30, fx.now, time.Time{}, "")
	empty1.ID = "g-u1-empty1"
	if err := fx.store.InsertGrant(ctx, empty1); err != nil {
		t.Fatalf("empty key 1: %v", err)
	}
	empty2 := fx.grant("u1", 1<<30, fx.now, time.Time{}, "")
	empty2.ID = "g-u1-empty2"
	if err := fx.store.InsertGrant(ctx, empty2); err != nil {
		t.Fatalf("empty key 2: %v", err)
	}
}

func TestState_GrossUsedCounter(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	// Gross committed counter as stored by the store. The net caliber
	// (ready resources bound to a user-scope OSS location excluded) is applied
	// above the store through the api.UsageExclusion port; resources and
	// storage_locations are assets-owned tables never read here.
	if _, err := fx.db.Exec(
		`INSERT INTO user_storage_states (user_id, used_bytes, updated_at) VALUES (?, ?, ?)`,
		"u1", 1000, sqldb.TimeText(fx.now),
	); err != nil {
		fx.t.Fatalf("seed state: %v", err)
	}
	used, granted, _, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if used != 1000 || granted != 0 {
		t.Fatalf("used=%d granted=%d, want 1000/0", used, granted)
	}
}

func TestReservation_UsageAndRelease(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	live := api.Reservation{
		ID: "res-1", UserID: "u1", UploadKey: "up-1", Size: 100,
		Day: fx.now.UTC().Format("2006-01-02"), ExpiresAt: fx.now.Add(time.Hour), CreatedAt: fx.now,
	}
	if err := fx.store.InsertReservation(ctx, live); err != nil {
		t.Fatalf("insert live reservation: %v", err)
	}
	expired := api.Reservation{
		ID: "res-2", UserID: "u1", UploadKey: "up-2", Size: 50,
		Day: fx.now.UTC().Format("2006-01-02"), ExpiresAt: fx.now.Add(-time.Hour), CreatedAt: fx.now.Add(-2 * time.Hour),
	}
	if err := fx.store.InsertReservation(ctx, expired); err != nil {
		t.Fatalf("insert expired reservation: %v", err)
	}

	reserved, daily, err := fx.store.Usage(ctx, "u1", live.Day, fx.now)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if reserved != 100 || daily != 100 {
		t.Fatalf("reserved=%d daily=%d, want 100/100", reserved, daily)
	}

	got, err := fx.store.Reservation(ctx, "u1", "up-1")
	if err != nil {
		t.Fatalf("read reservation: %v", err)
	}
	if got.Size != 100 {
		t.Fatalf("reservation size = %d, want 100", got.Size)
	}

	if _, err := fx.store.ReleaseReservation(ctx, "u1", "up-1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := fx.store.ReleaseReservation(ctx, "u1", "up-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("release again = %v, want ErrNotFound", err)
	}
}

func TestCommitReclaim_OverLimitClockMarkAndClear(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	// Commit 21 GB against the 20 GB default base: the clock starts.
	if _, err := fx.store.CommitUsage(ctx, "u1", 21<<30, fx.now); err != nil {
		t.Fatalf("commit usage: %v", err)
	}
	used, _, overSince, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if used != 21<<30 {
		t.Fatalf("used = %d, want 21 GB", used)
	}
	if overSince.IsZero() {
		t.Fatal("over-limit clock should be set after first breach")
	}

	// Reclaim 2 GB: back within the grant, the clock clears.
	if err := fx.store.ReclaimUsage(ctx, "u1", 2<<30, fx.now); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	used, _, overSince, err = fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if used != 19<<30 {
		t.Fatalf("used after reclaim = %d, want 19 GB", used)
	}
	if !overSince.IsZero() {
		t.Fatal("over-limit clock should be cleared back within grant")
	}
}

func TestInsertGrant_ClearsOverLimitClock(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()

	if _, err := fx.store.CommitUsage(ctx, "u1", 21<<30, fx.now); err != nil {
		t.Fatalf("commit usage: %v", err)
	}
	g := fx.grant("u1", 1<<30, fx.now, time.Time{}, "grant-clear")
	if err := fx.store.InsertGrant(ctx, g); err != nil {
		t.Fatalf("insert grant: %v", err)
	}
	_, _, overSince, err := fx.store.State(ctx, "u1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !overSince.IsZero() {
		t.Fatal("grant issuance should clear the clock once back within grant")
	}
}
