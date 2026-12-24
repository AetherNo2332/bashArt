package store

import (
	"context"
	"database/sql"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func fixedClock() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) }

func openSQLite(t *testing.T) (*S, *sql.DB) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.Apply(context.Background(), sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	wrapped, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	s, err := New(Deps{DB: wrapped, Now: fixedClock})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, sqlDB
}

func seed(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), statement, args...); err != nil {
		t.Fatalf("seed %q: %v", statement, err)
	}
}

func countRows(t *testing.T, db *sql.DB, statement string, args ...any) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&total); err != nil {
		t.Fatalf("count %q: %v", statement, err)
	}
	return total
}

// TestSQLite_LookupBindAndBinding covers the affiliate profile/binding port on
// a real migrated SQLite schema: the unique referred_user_id index makes a
// second bind a no-op, the binding join returns the promoter override, and an
// unknown code/user is the zero result.
func TestSQLite_LookupBindAndBinding(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"promoter-1", "promo", 1500, "2026-12-18T00:00:00Z", "2026-12-18T00:00:00Z")

	userID, bps, err := s.Lookup(ctx, "promo")
	if err != nil || userID != "promoter-1" || bps != 1500 {
		t.Fatalf("Lookup = %q %d %v", userID, bps, err)
	}
	if userID, bps, err := s.Lookup(ctx, "missing"); err != nil || userID != "" || bps != 0 {
		t.Fatalf("Lookup missing = %q %d %v", userID, bps, err)
	}

	promoter, bound, err := s.Bind(ctx, "promo", "u1", fixedClock())
	if err != nil || promoter != "promoter-1" || !bound {
		t.Fatalf("Bind = %q %v %v", promoter, bound, err)
	}
	againPromoter, againBound, err := s.Bind(ctx, "promo", "u1", fixedClock())
	if err != nil || againPromoter != "promoter-1" || againBound {
		t.Fatalf("repeat Bind = %q %v %v", againPromoter, againBound, err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM affiliate_bindings`); rows != 1 {
		t.Fatalf("binding rows = %d, want 1", rows)
	}
	if promoter, bound, err := s.Bind(ctx, "missing", "u2", fixedClock()); err != nil || promoter != "" || bound {
		t.Fatalf("unknown code Bind = %q %v %v", promoter, bound, err)
	}

	promoter, bps, err = s.Binding(ctx, "u1")
	if err != nil || promoter != "promoter-1" || bps != 1500 {
		t.Fatalf("Binding = %q %d %v", promoter, bps, err)
	}
	if promoter, bps, err := s.Binding(ctx, "unbound"); err != nil || promoter != "" || bps != 0 {
		t.Fatalf("Binding unbound = %q %d %v", promoter, bps, err)
	}
}

// TestSQLite_RecordIsIdempotentAndPages covers the commission row port: a
// replay of the same reference_key inserts nothing, and Page returns rows
// newest first with the full total.
func TestSQLite_RecordIsIdempotentAndPages(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	first := api.CommissionRecord{
		ID: "c1", ReferrerUserID: "promoter-1", ReferredUserID: "u1", OrderID: "order-1",
		OrderCreditsMicrocredits: *big.NewInt(500), RateBPS: 1500,
		AmountMicrocredits: *big.NewInt(75), ReferenceKey: "referral_commission:order-1",
		CreatedAt: time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC),
	}
	recorded, err := s.Record(ctx, first)
	if err != nil || !recorded {
		t.Fatalf("first Record = %v %v; want recorded", recorded, err)
	}
	replayed, err := s.Record(ctx, api.CommissionRecord{
		ID: "c1-replay", ReferrerUserID: "promoter-1", ReferredUserID: "u1", OrderID: "order-1",
		AmountMicrocredits: *big.NewInt(75), ReferenceKey: "referral_commission:order-1",
		CreatedAt: first.CreatedAt,
	})
	if err != nil || replayed {
		t.Fatalf("replayed Record = %v %v; want not recorded", replayed, err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM affiliate_commissions`); rows != 1 {
		t.Fatalf("commission rows = %d, want 1", rows)
	}
	if _, err := s.Record(ctx, api.CommissionRecord{
		ID: "c2", ReferrerUserID: "promoter-1", ReferredUserID: "u2", OrderID: "order-2",
		AmountMicrocredits: *big.NewInt(100), ReferenceKey: "referral_commission:order-2",
		CreatedAt: time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("second Record: %v", err)
	}

	page, total, err := s.Page(ctx, api.CommissionQuery{Page: 1, PageSize: 1})
	if err != nil || total != 2 || len(page) != 1 {
		t.Fatalf("Page = %d rows, total %d, err %v; want 1/2", len(page), total, err)
	}
	if page[0].ID != "c2" || page[0].AmountMicrocredits.Int64() != 100 {
		t.Fatalf("newest row = %+v, want c2/100", page[0])
	}
	if page[0].CreatedAt.UTC() != time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC) {
		t.Fatalf("created_at = %v", page[0].CreatedAt)
	}
	second, total, err := s.Page(ctx, api.CommissionQuery{Page: 2, PageSize: 1})
	if err != nil || total != 2 || len(second) != 1 || second[0].ID != "c1" {
		t.Fatalf("second page = %+v total %d err %v", second, total, err)
	}
	if second[0].OrderCreditsMicrocredits.Int64() != 500 || second[0].RateBPS != 1500 {
		t.Fatalf("snapshot columns = credits=%d bps=%d", second[0].OrderCreditsMicrocredits.Int64(), second[0].RateBPS)
	}
}

// TestSQLite_ProfileAndBonusGrants covers the lazy profile insert, the invitee
// user ID read and the bonus grant record seam on a real migrated schema.
func TestSQLite_ProfileAndBonusGrants(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	at := fixedClock()

	inserted, err := s.EnsureProfile(ctx, "u1", "promocode", at)
	if err != nil || !inserted {
		t.Fatalf("EnsureProfile = %v %v; want inserted", inserted, err)
	}
	// A second insert for the same user is a no-op; the generated code is kept.
	insertedAgain, err := s.EnsureProfile(ctx, "u1", "othercode", at)
	if err != nil || insertedAgain {
		t.Fatalf("repeat EnsureProfile = %v %v; want no-op", insertedAgain, err)
	}
	code, bps, err := s.ProfileByUserID(ctx, "u1")
	if err != nil || code != "promocode" || bps != 0 {
		t.Fatalf("ProfileByUserID = %q %d %v", code, bps, err)
	}

	seed(t, db, `INSERT INTO affiliate_bindings (id, referrer_user_id, referred_user_id, created_at) VALUES (?, ?, ?, ?)`,
		"b1", "u1", "u2", "2026-12-18T01:00:00Z")
	ids, err := s.InviteeUserIDs(ctx, "u1")
	if err != nil || len(ids) != 1 || ids[0] != "u2" {
		t.Fatalf("InviteeUserIDs = %+v %v", ids, err)
	}

	grant := api.BonusGrantRecord{
		ID: "g1", UserID: "u1", GrantType: api.GrantTypeSignup, GrantDay: "2026-12-18",
		ReferenceKey: "signup:u1", AmountMicrocredits: *big.NewInt(100), CreatedAt: at,
	}
	insertedGrant, err := s.InsertGrant(ctx, grant)
	if err != nil || !insertedGrant {
		t.Fatalf("InsertGrant = %v %v; want inserted", insertedGrant, err)
	}
	// Reference-key replay is a no-op.
	replay, err := s.InsertGrant(ctx, grant)
	if err != nil || replay {
		t.Fatalf("replay InsertGrant = %v %v; want no-op", replay, err)
	}
	byType, err := s.GrantRecordByType(ctx, "u1", api.GrantTypeSignup)
	if err != nil || byType.ID != "g1" || byType.AmountMicrocredits.Int64() != 100 {
		t.Fatalf("GrantRecordByType = %+v %v", byType, err)
	}
	missing, err := s.GrantRecordByType(ctx, "u1", api.GrantTypeCheckin)
	if err != nil || missing.ID != "" {
		t.Fatalf("missing checkin record = %+v %v", missing, err)
	}

	checkin := api.BonusGrantRecord{
		ID: "g2", UserID: "u1", GrantType: api.GrantTypeCheckin, GrantDay: "2026-12-18",
		ReferenceKey: "checkin:u1:2026-12-18", AmountMicrocredits: *big.NewInt(20), CreatedAt: at,
	}
	if _, err := s.InsertGrant(ctx, checkin); err != nil {
		t.Fatalf("InsertGrant checkin: %v", err)
	}
	dayRecord, err := s.CheckinRecord(ctx, "u1", "2026-12-18")
	if err != nil || dayRecord.ID != "g2" {
		t.Fatalf("CheckinRecord = %+v %v", dayRecord, err)
	}
	otherDay, err := s.CheckinRecord(ctx, "u1", "2026-12-19")
	if err != nil || otherDay.ID != "" {
		t.Fatalf("other day record = %+v %v", otherDay, err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM affiliate_bonus_grants`); rows != 2 {
		t.Fatalf("bonus grant rows = %d, want 2", rows)
	}
}

// TestSQLite_OverviewInviteesAndOwnCommissions covers the user-side read seam
// on a real migrated SQLite schema: profile lookup, referral stats
// aggregation, the invitee list with per-invitee commission summary, and the
// own-commission filter.
func TestSQLite_OverviewInviteesAndOwnCommissions(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"promoter-1", "promo", 1500, "2026-12-18T00:00:00Z", "2026-12-18T00:00:00Z")
	seed(t, db, `INSERT INTO affiliate_bindings (id, referrer_user_id, referred_user_id, created_at) VALUES (?, ?, ?, ?)`,
		"b1", "promoter-1", "u1", "2026-12-18T01:00:00Z")
	seed(t, db, `INSERT INTO affiliate_bindings (id, referrer_user_id, referred_user_id, created_at) VALUES (?, ?, ?, ?)`,
		"b2", "promoter-1", "u2", "2026-12-18T02:00:00Z")

	base := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	commissions := []api.CommissionRecord{
		{ID: "c1", ReferrerUserID: "promoter-1", ReferredUserID: "u1", OrderID: "order-1",
			AmountMicrocredits: *big.NewInt(75), ReferenceKey: "referral_commission:order-1", CreatedAt: base},
		{ID: "c2", ReferrerUserID: "promoter-1", ReferredUserID: "u2", OrderID: "order-2",
			AmountMicrocredits: *big.NewInt(100), ReferenceKey: "referral_commission:order-2", CreatedAt: base.Add(time.Hour)},
		{ID: "c3", ReferrerUserID: "promoter-1", ReferredUserID: "u2", OrderID: "order-3",
			AmountMicrocredits: *big.NewInt(50), ReferenceKey: "referral_commission:order-3", CreatedAt: base.Add(2 * time.Hour)},
	}
	for _, record := range commissions {
		if _, err := s.Record(ctx, record); err != nil {
			t.Fatalf("record %s: %v", record.ID, err)
		}
	}

	// Profile lookup: owned profile resolves, unknown user is the zero result.
	code, bps, err := s.ProfileByUserID(ctx, "promoter-1")
	if err != nil || code != "promo" || bps != 1500 {
		t.Fatalf("ProfileByUserID = %q %d %v", code, bps, err)
	}
	if code, bps, err := s.ProfileByUserID(ctx, "nobody"); err != nil || code != "" || bps != 0 {
		t.Fatalf("ProfileByUserID missing = %q %d %v", code, bps, err)
	}

	// Stats: two invitees, both paid, three commission rows, 225 microcredits.
	stats, err := s.Stats(ctx, "promoter-1")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.ReferredCount != 2 || stats.PaidInviteeCount != 2 || stats.CommissionCount != 3 ||
		stats.TotalCommissionMicrocredits.Int64() != 225 {
		t.Fatalf("Stats = %+v", stats)
	}
	empty, err := s.Stats(ctx, "nobody")
	if err != nil || empty.ReferredCount != 0 || empty.CommissionCount != 0 || empty.TotalCommissionMicrocredits.Int64() != 0 {
		t.Fatalf("Stats empty = %+v, err %v", empty, err)
	}

	// Invitees: newest binding first, per-invitee count and summed amount.
	invitees, total, err := s.Invitees(ctx, "promoter-1", 10, 0)
	if err != nil || total != 2 || len(invitees) != 2 {
		t.Fatalf("Invitees = %+v total %d err %v", invitees, total, err)
	}
	if invitees[0].ReferredUserID != "u2" || invitees[0].CommissionCount != 2 || invitees[0].CommissionMicrocredits.Int64() != 150 {
		t.Fatalf("newest invitee = %+v, want u2/2/150", invitees[0])
	}
	if invitees[1].ReferredUserID != "u1" || invitees[1].CommissionCount != 1 || invitees[1].CommissionMicrocredits.Int64() != 75 {
		t.Fatalf("older invitee = %+v, want u1/1/75", invitees[1])
	}
	page, total, err := s.Invitees(ctx, "promoter-1", 1, 1)
	if err != nil || total != 2 || len(page) != 1 || page[0].ReferredUserID != "u1" {
		t.Fatalf("invitee page 2 = %+v total %d err %v", page, total, err)
	}

	// Own commissions: only rows where the caller is the referrer.
	own, total, err := s.OwnCommissions(ctx, "promoter-1", api.CommissionQuery{Page: 1, PageSize: 10})
	if err != nil || total != 3 || len(own) != 3 {
		t.Fatalf("OwnCommissions = %+v total %d err %v", own, total, err)
	}
	if own[0].ReferredUserID != "u2" || own[0].AmountMicrocredits.Int64() != 50 {
		t.Fatalf("newest own commission = %+v, want c3/u2/50", own[0])
	}
	other, total, err := s.OwnCommissions(ctx, "nobody", api.CommissionQuery{Page: 1, PageSize: 10})
	if err != nil || total != 0 || len(other) != 0 {
		t.Fatalf("own commissions for nobody = %+v total %d err %v", other, total, err)
	}
}

// fakeDB is a minimal tx.DB double for the constructor validation test; it
// never executes a statement.
type fakeDB struct{}

func (fakeDB) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (fakeDB) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, nil
}
func (fakeDB) Atomic(context.Context, func(tx.Tx) error) error { return nil }

func TestNewValidatesDeps(t *testing.T) {
	if _, err := New(Deps{}); err != ErrMissingDB {
		t.Fatalf("missing db error = %v", err)
	}
	if _, err := New(Deps{DB: fakeDB{}}); err != ErrMissingClock {
		t.Fatalf("missing clock error = %v", err)
	}
	if _, err := New(Deps{DB: fakeDB{}, Now: fixedClock}); err != nil {
		t.Fatalf("valid deps error = %v", err)
	}
}