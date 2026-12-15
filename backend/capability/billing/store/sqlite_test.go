package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	billingorder "bashart/backend/capability/billing/order"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// This file is the real-database half of the store's proof. Every test below
// opens a migrated SQLite database, drives the store port, and then reads the
// rows back through SQL. No fakeDB is involved: a wrong statement, a missing
// FOR UPDATE guard or an upsert that does not match its partial index fails
// here instead of being papered over by a mock that returns whatever the
// implementation asked for.
//
// SQLite is the dialect under test on purpose. It is the one the old-style
// `ON CONFLICT (a, b) DO NOTHING` silently breaks on (a partial unique index is
// not a legal arbiter unless its predicate is repeated), and it is the one where
// `FOR UPDATE` must never be rendered.

// openSQLite returns a migrated in-memory database and the store on top of it.
func openSQLite(t *testing.T) (*S, *sql.DB) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// modernc's :memory: database is per connection: one connection keeps the
	// migrated schema visible to every later statement of the test.
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.Apply(context.Background(), sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	s, err := New(Deps{DB: WrapSQL(sqlDB, SQLite), Dialect: SQLite, Now: fixedClock})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, sqlDB
}

// seed inserts fixture rows the store has no write port for.
func seed(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), statement, args...); err != nil {
		t.Fatalf("seed %q: %v", statement, err)
	}
}

// countRows reads one COUNT(*) value.
func countRows(t *testing.T, db *sql.DB, statement string, args ...any) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&total); err != nil {
		t.Fatalf("count %q: %v", statement, err)
	}
	return total
}

// textValue reads one TEXT column.
func textValue(t *testing.T, db *sql.DB, statement string, args ...any) string {
	t.Helper()
	var value string
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&value); err != nil {
		t.Fatalf("read text %q: %v", statement, err)
	}
	return value
}

// intValue reads one integer column.
func intValue(t *testing.T, db *sql.DB, statement string, args ...any) int64 {
	t.Helper()
	var value int64
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&value); err != nil {
		t.Fatalf("read int %q: %v", statement, err)
	}
	return value
}

// TestSQLite_LedgerApplyMovesTheAccountOncePerReferenceKey is the ledger
// idempotency proof on a real database: the second Apply of the same
// reference_key writes no row, moves no balance and reports applied=false with
// the current account.
func TestSQLite_LedgerApplyMovesTheAccountOncePerReferenceKey(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	entry := api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "payment_topup", Memo: "top-up",
		ReferenceKey: "payment:p1", OrderID: "p1", ActorUserID: "u1",
		AmountMicrocredits: bigOf(700), CreatedAt: fixedAt,
	}

	first, applied, err := s.Apply(ctx, entry, bigOf(700), bigOf(0))
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if !applied {
		t.Fatal("a fresh reference key was treated as a replay")
	}
	if first.AvailableMicrocredits.Int64() != 700 || first.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("account = %s/%s", first.AvailableMicrocredits.String(), first.ReservedMicrocredits.String())
	}
	if first.Version != 1 {
		t.Fatalf("version = %d, want 1", first.Version)
	}

	// The replay carries a different entry id: only the reference key may decide.
	replay := entry
	replay.ID = "e2"
	second, appliedAgain, err := s.Apply(ctx, replay, bigOf(700), bigOf(0))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if appliedAgain {
		t.Fatal("the same reference_key was applied twice")
	}
	if second.AvailableMicrocredits.Int64() != 700 || second.Version != 1 {
		t.Fatalf("replay account = %s version %d, want 700 version 1",
			second.AvailableMicrocredits.String(), second.Version)
	}

	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); rows != 1 {
		t.Fatalf("ledger rows = %d, want 1", rows)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "payment:p1"); rows != 1 {
		t.Fatalf("rows for the reference key = %d, want 1", rows)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 700 {
		t.Fatalf("stored available = %d, want 700", available)
	}
	if version := intValue(t, db, `SELECT version FROM credit_accounts WHERE user_id = ?`, "u1"); version != 1 {
		t.Fatalf("stored version = %d, want 1", version)
	}
	// The snapshot on the entry is the post-movement one.
	if after := intValue(t, db, `SELECT available_after FROM credit_ledger_entries WHERE id = ?`, "e1"); after != 700 {
		t.Fatalf("available_after = %d, want 700", after)
	}
	// Account() reads the same row the movement wrote.
	account, err := s.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 700 {
		t.Fatalf("Account() = %s", account.AvailableMicrocredits.String())
	}
}

// TestSQLite_LedgerApplyKeepsOneRowUnderThirtyConcurrentWriters is the -race
// proof that the account row lock plus the partial unique index (and nothing
// process-local) is what serializes the movement.
func TestSQLite_LedgerApplyKeepsOneRowUnderThirtyConcurrentWriters(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	const writers = 30
	var (
		wg      sync.WaitGroup
		start   = make(chan struct{})
		applied = make([]bool, writers)
		errs    = make([]error, writers)
		seen    = make([]int64, writers)
	)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			account, ok, err := s.Apply(ctx, api.LedgerEntry{
				ID: fmt.Sprintf("e-%d", i), UserID: "u1", EntryType: "redeem",
				ReferenceKey: "redeem:winner", AmountMicrocredits: bigOf(100), CreatedAt: fixedAt,
			}, bigOf(100), bigOf(0))
			applied[i], errs[i], seen[i] = ok, err, account.AvailableMicrocredits.Int64()
		}(i)
	}
	close(start)
	wg.Wait()

	winners := 0
	for i := 0; i < writers; i++ {
		if errs[i] != nil {
			t.Fatalf("writer %d failed: %v", i, errs[i])
		}
		if applied[i] {
			winners++
		}
		if seen[i] != 100 {
			t.Fatalf("writer %d saw available %d, want 100: every caller must observe the single applied movement", i, seen[i])
		}
	}
	if winners != 1 {
		t.Fatalf("applied writers = %d, want exactly 1", winners)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "redeem:winner"); rows != 1 {
		t.Fatalf("ledger rows for the reference key = %d, want 1", rows)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 100 {
		t.Fatalf("stored available = %d, want 100", available)
	}
}

// TestSQLite_EntriesPageAndFilterInSQL proves pagination, the total and the
// entry-type filter against real rows: the seven "income" types are resolved
// before the store, and the store filters them in the WHERE clause.
func TestSQLite_EntriesPageAndFilterInSQL(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	income := []string{
		"redeem", "admin_grant", "admin_adjustment", "signup_bonus",
		"checkin_bonus", "payment_topup", "referral_commission",
	}
	// Seven income movements make 700 available; then three in-flight order
	// movements (reserve, settle, reserve) that are NOT income.
	at := fixedAt
	for i, entryType := range income {
		if _, _, err := s.Apply(ctx, api.LedgerEntry{
			ID: fmt.Sprintf("in-%d", i), UserID: "u1", EntryType: entryType,
			ReferenceKey: fmt.Sprintf("income:%d", i), AmountMicrocredits: bigOf(100),
			CreatedAt: at.Add(time.Duration(i) * time.Minute),
		}, bigOf(100), bigOf(0)); err != nil {
			t.Fatalf("income %s: %v", entryType, err)
		}
	}
	spends := []struct {
		id, entryType    string
		available, held  int64
		minutesAfterBase int
	}{
		{"sp-0", "order_reserve", -10, 10, 7},
		{"sp-1", "order_settle", 0, -10, 8},
		{"sp-2", "order_reserve", -10, 10, 9},
	}
	for _, spend := range spends {
		if _, _, err := s.Apply(ctx, api.LedgerEntry{
			ID: spend.id, UserID: "u1", EntryType: spend.entryType,
			ReferenceKey: "spend:" + spend.id, AmountMicrocredits: bigOf(10),
			CreatedAt: at.Add(time.Duration(spend.minutesAfterBase) * time.Minute),
		}, bigOf(spend.available), bigOf(spend.held)); err != nil {
			t.Fatalf("spend %s: %v", spend.id, err)
		}
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); rows != 10 {
		t.Fatalf("ledger rows = %d, want 10", rows)
	}

	// Page 1 and page 2 of the unfiltered ledger: newest first, no overlap.
	page1, total, err := s.Entries(ctx, "u1", nil, 3, 0)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if total != 10 {
		t.Fatalf("page 1 total = %d, want 10", total)
	}
	if len(page1) != 3 {
		t.Fatalf("page 1 rows = %d, want 3", len(page1))
	}
	wantFirst := []string{"sp-2", "sp-1", "sp-0"}
	for i, want := range wantFirst {
		if page1[i].ID != want {
			t.Fatalf("page 1 row %d = %s, want %s (newest first)", i, page1[i].ID, want)
		}
	}
	page2, total2, err := s.Entries(ctx, "u1", nil, 3, 3)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if total2 != 10 {
		t.Fatalf("page 2 total = %d, want 10", total2)
	}
	wantSecond := []string{"in-6", "in-5", "in-4"}
	for i, want := range wantSecond {
		if page2[i].ID != want {
			t.Fatalf("page 2 row %d = %s, want %s", i, page2[i].ID, want)
		}
	}
	// The stored snapshot is decoded back into the entry.
	if page2[0].AvailableAfterMicrocredits.Int64() <= 0 || page2[0].EntryType != "referral_commission" {
		t.Fatalf("page 2 row = %+v", page2[0])
	}

	// The income aggregate returns exactly the seven credit types, filtered in
	// SQL: a page that only holds expense rows cannot widen it.
	incomePage, incomeTotal, err := s.Entries(ctx, "u1", income, 100, 0)
	if err != nil {
		t.Fatalf("income page: %v", err)
	}
	if incomeTotal != 7 || len(incomePage) != 7 {
		t.Fatalf("income rows = %d/%d, want 7/7", len(incomePage), incomeTotal)
	}
	allowed := map[string]bool{}
	for _, entryType := range income {
		allowed[entryType] = true
	}
	for _, row := range incomePage {
		if !allowed[row.EntryType] {
			t.Fatalf("an expense type leaked into the income aggregate: %s", row.EntryType)
		}
	}

	// One exact type filter.
	reservedOnly, reservedTotal, err := s.Entries(ctx, "u1", []string{"order_reserve"}, 10, 0)
	if err != nil {
		t.Fatalf("reserve page: %v", err)
	}
	if reservedTotal != 2 || len(reservedOnly) != 2 {
		t.Fatalf("order_reserve rows = %d/%d, want 2/2", len(reservedOnly), reservedTotal)
	}
	for _, row := range reservedOnly {
		if row.EntryType != "order_reserve" {
			t.Fatalf("unexpected type %s", row.EntryType)
		}
	}

	// An unknown type matches nothing, and another user has no ledger at all.
	if rows, total, err := s.Entries(ctx, "u1", []string{"not_a_type"}, 10, 0); err != nil || len(rows) != 0 || total != 0 {
		t.Fatalf("unknown type = %d rows, total %d, err %v", len(rows), total, err)
	}
	if rows, total, err := s.Entries(ctx, "u2", nil, 10, 0); err != nil || len(rows) != 0 || total != 0 {
		t.Fatalf("other user = %d rows, total %d, err %v", len(rows), total, err)
	}
}

// TestSQLite_OrdersInsertIsIdempotentOnUserKey covers the (user_id,
// idempotency_key) partial unique index: a replay returns the stored order, and
// two orders without a key coexist because the index ignores empty values.
func TestSQLite_OrdersInsertIsIdempotentOnUserKey(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	first := api.Order{
		ID: "o1", UserID: "u1", Capability: "text", Status: "reserved",
		ReservedMicrocredits: bigOf(300), ActualMicrocredits: bigOf(0),
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(500), MultiplierBPS: 12000,
		IdempotencyKey: "k1", CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}
	stored, created, err := s.Insert(ctx, first)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if !created || stored.ID != "o1" {
		t.Fatalf("first insert created=%v id=%q", created, stored.ID)
	}

	// A replay with a different id and status must not overwrite the row.
	replay := first
	replay.ID, replay.Status = "o2", "running"
	replayed, created, err := s.Insert(ctx, replay)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if created {
		t.Fatal("a replay was reported as a new order")
	}
	if replayed.ID != "o1" || replayed.Status != "reserved" {
		t.Fatalf("replay returned %q/%q, want the stored o1/reserved", replayed.ID, replayed.Status)
	}

	// The full row round-trips through Get.
	loaded, err := s.Get(ctx, "o1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if loaded.ID != "o1" || loaded.Capability != "text" || loaded.Status != "reserved" {
		t.Fatalf("loaded = %+v", loaded)
	}
	if loaded.ReservedMicrocredits.Int64() != 300 || loaded.ChargeLimitMicrocredits.Int64() != 500 {
		t.Fatalf("amounts = %s/%s", loaded.ReservedMicrocredits.String(), loaded.ChargeLimitMicrocredits.String())
	}
	if !loaded.ChargeLimitSet || loaded.MultiplierBPS != 12000 {
		t.Fatalf("flags = %v/%d", loaded.ChargeLimitSet, loaded.MultiplierBPS)
	}
	if !loaded.CreatedAt.Equal(fixedAt) || !loaded.UpdatedAt.Equal(fixedAt) {
		t.Fatalf("timestamps = %v/%v", loaded.CreatedAt, loaded.UpdatedAt)
	}
	if !loaded.StartedAt.IsZero() || !loaded.SettledAt.IsZero() || !loaded.RefundedAt.IsZero() {
		t.Fatalf("an unset timestamp was not decoded as zero: %+v", loaded)
	}

	// Two orders with an empty idempotency key coexist: the partial unique
	// index only guards real keys.
	for _, id := range []string{"o3", "o4"} {
		order := first
		order.ID, order.IdempotencyKey = id, ""
		if _, created, err := s.Insert(ctx, order); err != nil || !created {
			t.Fatalf("empty-key order %s created=%v err=%v", id, created, err)
		}
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); rows != 3 {
		t.Fatalf("order rows = %d, want 3", rows)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE idempotency_key = ''`); rows != 2 {
		t.Fatalf("empty-key rows = %d, want 2", rows)
	}
}

// TestSQLite_OrdersUpdateIsStatusGuarded is the conditional update: a stale
// expectation is ErrIllegalTransition and leaves the row byte-identical.
func TestSQLite_OrdersUpdateIsStatusGuarded(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	if _, created, err := s.Insert(ctx, api.Order{
		ID: "o1", UserID: "u1", Capability: "video", Status: "reserved",
		ReservedMicrocredits: bigOf(900), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(900),
		MultiplierBPS: 10000, IdempotencyKey: "k1", CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}); err != nil || !created {
		t.Fatalf("insert created=%v err=%v", created, err)
	}

	settled := api.Order{
		ID: "o1", UserID: "u1", Capability: "video", Status: "settled",
		ReservedMicrocredits: bigOf(900), ActualMicrocredits: bigOf(640),
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(900), MultiplierBPS: 10000,
		ProviderReqID: "prov-1", IdempotencyKey: "k1",
		SettledAt: fixedAt.Add(time.Minute), CreatedAt: fixedAt, UpdatedAt: fixedAt.Add(time.Minute),
	}
	updated, err := s.Update(ctx, settled, "reserved")
	if err != nil {
		t.Fatalf("legal transition: %v", err)
	}
	if updated.Status != "settled" || updated.ActualMicrocredits.Int64() != 640 {
		t.Fatalf("updated = %+v", updated)
	}

	// Everything the illegal write would touch, snapshotted before it runs.
	before := struct {
		status, provider, updatedAt string
		actual                      int64
	}{
		textValue(t, db, `SELECT status FROM billing_orders WHERE id = ?`, "o1"),
		textValue(t, db, `SELECT provider_req_id FROM billing_orders WHERE id = ?`, "o1"),
		textValue(t, db, `SELECT updated_at FROM billing_orders WHERE id = ?`, "o1"),
		intValue(t, db, `SELECT actual_microcredits FROM billing_orders WHERE id = ?`, "o1"),
	}
	refund := settled
	refund.Status, refund.ActualMicrocredits = "refunded", bigOf(1)
	refund.UpdatedAt = fixedAt.Add(2 * time.Minute)
	if _, err := s.Update(ctx, refund, "reserved"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("stale status = %v, want ErrIllegalTransition", err)
	}
	after := struct {
		status, provider, updatedAt string
		actual                      int64
	}{
		textValue(t, db, `SELECT status FROM billing_orders WHERE id = ?`, "o1"),
		textValue(t, db, `SELECT provider_req_id FROM billing_orders WHERE id = ?`, "o1"),
		textValue(t, db, `SELECT updated_at FROM billing_orders WHERE id = ?`, "o1"),
		intValue(t, db, `SELECT actual_microcredits FROM billing_orders WHERE id = ?`, "o1"),
	}
	if before != after {
		t.Fatalf("a refused transition changed the row: %+v -> %+v", before, after)
	}
	if after.status != "settled" || after.actual != 640 {
		t.Fatalf("row = %+v, want the settled row", after)
	}

	// A missing order is refused too: the guard cannot update nothing.
	if _, err := s.Update(ctx, api.Order{ID: "nope", Status: "settled"}, "reserved"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("missing order = %v, want ErrIllegalTransition", err)
	}
}

// TestSQLite_PatrolScanFiltersByStatusAndCutoff drives the patrol query against
// real timestamp text: only the requested statuses at or before the cutoff, at
// most limit rows, newest first.
func TestSQLite_PatrolScanFiltersByStatusAndCutoff(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	fixtures := []struct {
		id, status string
		age        time.Duration
	}{
		{"o-reserved-old", "reserved", -3 * time.Minute},
		{"o-running", "running", -2 * time.Minute},
		{"o-reserved-new", "reserved", -1 * time.Minute},
		{"o-settled", "settled", -1 * time.Minute},
	}
	for _, fixture := range fixtures {
		at := fixedAt.Add(fixture.age)
		if _, created, err := s.Insert(ctx, api.Order{
			ID: fixture.id, UserID: "u1", Capability: "text", Status: fixture.status,
			ReservedMicrocredits: bigOf(100), ChargeLimitMicrocredits: bigOf(100),
			MultiplierBPS: 10000, IdempotencyKey: fixture.id,
			CreatedAt: at, UpdatedAt: at,
		}); err != nil || !created {
			t.Fatalf("insert %s created=%v err=%v", fixture.id, created, err)
		}
	}

	cutoff := fixedAt.Add(-90 * time.Second) // -1m30s: the two oldest qualify
	orders, err := s.Scan(ctx, []string{"reserved", "running"}, cutoff, 10)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(orders) != 2 {
		t.Fatalf("scan rows = %d, want 2", len(orders))
	}
	if orders[0].ID != "o-running" || orders[1].ID != "o-reserved-old" {
		t.Fatalf("scan order = %s, %s (want newest first)", orders[0].ID, orders[1].ID)
	}

	limited, err := s.Scan(ctx, []string{"reserved", "running"}, fixedAt, 1)
	if err != nil {
		t.Fatalf("limited scan: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != "o-reserved-new" {
		t.Fatalf("limited scan = %v", limited)
	}

	// An empty status list matches nothing: the safe reading of "no filter".
	none, err := s.Scan(ctx, nil, fixedAt, 10)
	if err != nil {
		t.Fatalf("empty scan: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("empty status list returned %d rows", len(none))
	}

	// ActivePayments counts pending top-ups only.
	seed(t, db, `INSERT INTO payment_orders (id, user_id, product_id, provider, amount_cents, currency, status, created_at, updated_at)
		VALUES ('p1','u1','prod','testpay',100,'CNY','pending',?,'x')`, queryTime(fixedAt))
	seed(t, db, `INSERT INTO payment_orders (id, user_id, product_id, provider, amount_cents, currency, status, created_at, updated_at)
		VALUES ('p2','u1','prod','testpay',100,'CNY','pending',?,'x')`, queryTime(fixedAt))
	seed(t, db, `INSERT INTO payment_orders (id, user_id, product_id, provider, amount_cents, currency, status, created_at, updated_at)
		VALUES ('p3','u1','prod','testpay',100,'CNY','paid',?,'x')`, queryTime(fixedAt))
	seed(t, db, `INSERT INTO payment_orders (id, user_id, product_id, provider, amount_cents, currency, status, created_at, updated_at)
		VALUES ('p4','u2','prod','testpay',100,'CNY','pending',?,'x')`, queryTime(fixedAt))
	active, err := s.ActivePayments(ctx, "u1")
	if err != nil {
		t.Fatalf("active payments: %v", err)
	}
	if active != 2 {
		t.Fatalf("active payments = %d, want 2", active)
	}
	if active, err := s.ActivePayments(ctx, "u-unknown"); err != nil || active != 0 {
		t.Fatalf("unknown user active = %d, err %v", active, err)
	}
}

// queryTime mirrors the store's timestamp codec for fixture rows.
func queryTime(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

// TestSQLite_PatrolRecordsReconciliationRunAndItems proves the T+1 run is
// written as one header plus one row per item, stamped by the injected clock.
func TestSQLite_PatrolRecordsReconciliationRunAndItems(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	report := api.ReconcileReport{
		Day: "2026-12-14", RunID: "run-2026-12-14", Checked: 42, Mismatched: 2,
		Items: []string{
			"missing_order||prov-1 has no local order",
			"amount_mismatch|p1|local 100 cents, provider 200 cents",
		},
	}
	if err := s.RecordReconciliation(ctx, report); err != nil {
		t.Fatalf("record: %v", err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_runs`); rows != 1 {
		t.Fatalf("run rows = %d, want 1", rows)
	}
	if status := textValue(t, db, `SELECT status FROM payment_reconciliation_runs WHERE id = ?`, report.RunID); status != "done" {
		t.Fatalf("run status = %q", status)
	}
	if checked := intValue(t, db, `SELECT checked FROM payment_reconciliation_runs WHERE id = ?`, report.RunID); checked != 42 {
		t.Fatalf("checked = %d", checked)
	}
	if mismatched := intValue(t, db, `SELECT mismatched FROM payment_reconciliation_runs WHERE id = ?`, report.RunID); mismatched != 2 {
		t.Fatalf("mismatched = %d", mismatched)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_items WHERE run_id = ?`, report.RunID); rows != 2 {
		t.Fatalf("item rows = %d, want 2", rows)
	}
	// Item rows are "kind|payment_order_id|detail", split on the first two pipes
	// so a detail may contain anything else.
	if kind := textValue(t, db, `SELECT kind FROM payment_reconciliation_items WHERE id = ?`, report.RunID+"-0"); kind != "missing_order" {
		t.Fatalf("item 0 kind = %q", kind)
	}
	if order := textValue(t, db, `SELECT payment_order_id FROM payment_reconciliation_items WHERE id = ?`, report.RunID+"-0"); order != "" {
		t.Fatalf("item 0 payment order = %q, want empty", order)
	}
	if detail := textValue(t, db, `SELECT detail FROM payment_reconciliation_items WHERE id = ?`, report.RunID+"-0"); detail != "prov-1 has no local order" {
		t.Fatalf("item 0 detail = %q", detail)
	}
	if kind := textValue(t, db, `SELECT kind FROM payment_reconciliation_items WHERE id = ?`, report.RunID+"-1"); kind != "amount_mismatch" {
		t.Fatalf("item 1 kind = %q", kind)
	}
	if order := textValue(t, db, `SELECT payment_order_id FROM payment_reconciliation_items WHERE id = ?`, report.RunID+"-1"); order != "p1" {
		t.Fatalf("item 1 payment order = %q", order)
	}
	// The injected clock, not the process clock, stamps the run and its items.
	if created := textValue(t, db, `SELECT created_at FROM payment_reconciliation_runs WHERE id = ?`, report.RunID); created != queryTime(fixedAt) {
		t.Fatalf("run created_at = %q, want %q", created, queryTime(fixedAt))
	}
	for _, id := range []string{report.RunID + "-0", report.RunID + "-1"} {
		if created := textValue(t, db, `SELECT created_at FROM payment_reconciliation_items WHERE id = ?`, id); created != queryTime(fixedAt) {
			t.Fatalf("item %s created_at = %q, want %q", id, created, queryTime(fixedAt))
		}
	}
}

// TestSQLite_ShopPublishesABatchAndClaimsACodeOnce covers the redeem batch write
// (up to the documented 5000-code ceiling) and the atomic claim.
func TestSQLite_ShopPublishesABatchAndClaimsACodeOnce(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	codes := make([]string, 5000)
	for i := range codes {
		codes[i] = fmt.Sprintf("%032x", i)
	}
	batch := api.RedeemBatch{
		ID: "batch-1", CreatedBy: "admin", Count: len(codes), Microcredits: bigOf(50),
		Note: "promo", CreatedAt: fixedAt, Codes: codes,
	}
	if err := s.PublishBatch(ctx, batch); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM redeem_batches`); rows != 1 {
		t.Fatalf("batch rows = %d, want 1", rows)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM redeem_codes WHERE batch_id = ?`, batch.ID); rows != 5000 {
		t.Fatalf("code rows = %d, want 5000", rows)
	}
	if amount := intValue(t, db, `SELECT amount_microcredits FROM redeem_codes WHERE code = ?`, codes[0]); amount != 50 {
		t.Fatalf("code amount = %d, want 50", amount)
	}
	if redeemed := textValue(t, db, `SELECT redeemed_by FROM redeem_codes WHERE code = ?`, codes[0]); redeemed != "" {
		t.Fatalf("a fresh code is already redeemed by %q", redeemed)
	}

	claimAt := fixedAt.Add(time.Minute)
	value, err := s.ClaimCode(ctx, codes[0], "u1", claimAt)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if value.Int64() != 50 {
		t.Fatalf("claim value = %s, want 50", value.String())
	}
	if redeemed := textValue(t, db, `SELECT redeemed_by FROM redeem_codes WHERE code = ?`, codes[0]); redeemed != "u1" {
		t.Fatalf("redeemed_by = %q", redeemed)
	}
	if redeemedAt := textValue(t, db, `SELECT redeemed_at FROM redeem_codes WHERE code = ?`, codes[0]); redeemedAt != queryTime(claimAt) {
		t.Fatalf("redeemed_at = %q, want %q", redeemedAt, queryTime(claimAt))
	}

	if _, err := s.ClaimCode(ctx, codes[0], "u2", claimAt); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("second claim = %v, want ErrInvalidRequest", err)
	}
	if redeemed := textValue(t, db, `SELECT redeemed_by FROM redeem_codes WHERE code = ?`, codes[0]); redeemed != "u1" {
		t.Fatalf("a lost claim overwrote the winner: %q", redeemed)
	}
	if _, err := s.ClaimCode(ctx, "ffffffffffffffffffffffffffffffff", "u1", claimAt); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown code = %v, want ErrNotFound", err)
	}

	// A batch that cannot be written whole writes nothing: the duplicate code
	// collides on the primary key and the transaction rolls back the header too.
	broken := api.RedeemBatch{
		ID: "batch-2", CreatedBy: "admin", Count: 2, Microcredits: bigOf(5),
		CreatedAt: fixedAt, Codes: []string{"duplicate", "duplicate"},
	}
	if err := s.PublishBatch(ctx, broken); err == nil {
		t.Fatal("a batch with a duplicated code was accepted")
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM redeem_batches WHERE id = ?`, broken.ID); rows != 0 {
		t.Fatalf("a failed batch left its header behind: %d rows", rows)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM redeem_codes WHERE batch_id = ?`, broken.ID); rows != 0 {
		t.Fatalf("a failed batch left %d code rows behind", rows)
	}
}

// TestSQLite_ShopReadsTheTopupProduct pins the product projection payment relies
// on: the price is the stored value, an inactive product still reads back (the
// caller refuses it), and an unknown id is the empty product, not an error.
func TestSQLite_ShopReadsTheTopupProduct(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','100 credits',100000000,999,'CNY',3,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-off','retired',50000000,499,'CNY',0,FALSE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	product, err := s.Product(ctx, "prod-1")
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if product.ID != "prod-1" || product.Name != "100 credits" {
		t.Fatalf("product = %+v", product)
	}
	if product.Microcredits.Int64() != 100_000_000 || product.PriceCents != 999 || product.Currency != "CNY" {
		t.Fatalf("product price = %+v", product)
	}
	if product.Stock != 3 || !product.Active {
		t.Fatalf("product stock/active = %d/%v", product.Stock, product.Active)
	}
	retired, err := s.Product(ctx, "prod-off")
	if err != nil {
		t.Fatalf("retired product: %v", err)
	}
	if retired.Active || retired.Stock != 0 {
		t.Fatalf("retired product = %+v", retired)
	}

	missing, err := s.Product(ctx, "prod-unknown")
	if err != nil {
		t.Fatalf("unknown product must be the empty product, got error %v", err)
	}
	if missing.ID != "" {
		// payment.CreateOrder refuses the purchase on exactly this test.
		t.Fatalf("unknown product id = %q, want the empty product", missing.ID)
	}
}

// TestSQLite_PaymentsReserveStockOnceAndReleaseItOnClose is the checkout
// inventory proof: reserve in the same transaction, replay without a second
// reservation, refuse an empty stock, and return the unit when the order closes.
func TestSQLite_PaymentsReserveStockOnceAndReleaseItOnClose(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','100 credits',100000000,999,'CNY',1,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	draft := api.PaymentOrder{
		ID: "p1", UserID: "u1", ProductID: "prod-1", Provider: "testpay",
		AmountCents: 999, Currency: "CNY", Status: "pending", IdempotencyKey: "k1",
		CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}
	draft.CreditedMicrocredits = bigOf(100_000_000)
	stored, created, err := s.Create(ctx, draft)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !created || stored.ID != "p1" || !stored.StockReserved {
		t.Fatalf("create = created %v, %+v", created, stored)
	}
	if stock := intValue(t, db, `SELECT stock FROM topup_products WHERE id = ?`, "prod-1"); stock != 0 {
		t.Fatalf("stock after reserve = %d, want 0", stock)
	}
	if reserved := intValue(t, db, `SELECT stock_reserved FROM payment_orders WHERE id = ?`, "p1"); reserved != 1 {
		t.Fatalf("stock_reserved = %d, want 1", reserved)
	}

	// Replay: same (user_id, idempotency_key), different row id.
	replay := draft
	replay.ID = "p2"
	replayed, created, err := s.Create(ctx, replay)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if created {
		t.Fatal("a replay was reported as a new checkout")
	}
	if replayed.ID != "p1" || !replayed.StockReserved {
		t.Fatalf("replay returned %+v", replayed)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM payment_orders`); rows != 1 {
		t.Fatalf("payment rows = %d, want 1", rows)
	}
	if stock := intValue(t, db, `SELECT stock FROM topup_products WHERE id = ?`, "prod-1"); stock != 0 {
		t.Fatalf("a replay reserved a second unit: stock %d", stock)
	}

	// No stock left: the whole checkout is rolled back, not partially written.
	second := draft
	second.ID, second.IdempotencyKey = "p3", "k2"
	if _, _, err := s.Create(ctx, second); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("empty stock = %v, want ErrLimitExceeded", err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM payment_orders WHERE idempotency_key = ?`, "k2"); rows != 0 {
		t.Fatalf("a refused checkout left %d rows behind", rows)
	}

	// Closing the order returns the unit exactly once.
	closed := stored
	closed.Status, closed.StockReserved = "closed", false
	closed.ProviderOrderID = "prov-1"
	closed.UpdatedAt = fixedAt.Add(time.Minute)
	advanced, err := s.Advance(ctx, closed, "pending")
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if advanced.Status != "closed" || advanced.StockReserved {
		t.Fatalf("advanced = %+v", advanced)
	}
	if stock := intValue(t, db, `SELECT stock FROM topup_products WHERE id = ?`, "prod-1"); stock != 1 {
		t.Fatalf("stock after close = %d, want 1", stock)
	}
	if status := textValue(t, db, `SELECT status FROM payment_orders WHERE id = ?`, "p1"); status != "closed" {
		t.Fatalf("stored status = %q", status)
	}
	if reserved := intValue(t, db, `SELECT stock_reserved FROM payment_orders WHERE id = ?`, "p1"); reserved != 0 {
		t.Fatalf("stored stock_reserved = %d, want 0", reserved)
	}

	// A second close cannot match the expected status and must not return a
	// second unit.
	if _, err := s.Advance(ctx, closed, "pending"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("second close = %v, want ErrIllegalTransition", err)
	}
	if stock := intValue(t, db, `SELECT stock FROM topup_products WHERE id = ?`, "prod-1"); stock != 1 {
		t.Fatalf("a refused close returned another unit: stock %d", stock)
	}

	// Find resolves the provider reference written by Advance.
	found, err := s.Find(ctx, "testpay", "prov-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if found.ID != "p1" || found.Status != "closed" || found.AmountCents != 999 {
		t.Fatalf("found = %+v", found)
	}
	if found.CreditedMicrocredits.Int64() != 100_000_000 {
		t.Fatalf("found credited = %s", found.CreditedMicrocredits.String())
	}
	if !found.CreatedAt.Equal(fixedAt) || !found.UpdatedAt.Equal(fixedAt.Add(time.Minute)) {
		t.Fatalf("found timestamps = %v/%v", found.CreatedAt, found.UpdatedAt)
	}
	if unknown, err := s.Find(ctx, "testpay", "prov-unknown"); err != nil || unknown.ID != "" {
		t.Fatalf("unknown reference = %+v, err %v", unknown, err)
	}
}

// TestSQLite_ProfilesLookupBindsOnceAndRecordsCommissionOnce covers the referral
// seam: the code resolves its owner, a second bind is a no-op, and the
// commission row is idempotent on its reference key with an injected timestamp.
func TestSQLite_ProfilesLookupBindsOnceAndRecordsCommissionOnce(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO referral_profiles (user_id, code, commission_bps, created_at, updated_at)
		VALUES ('u-ref','refcode',500,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	referrer, bps, err := s.Lookup(ctx, "refcode")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if referrer != "u-ref" || bps != 500 {
		t.Fatalf("lookup = %q/%d", referrer, bps)
	}
	if referrer, bps, err := s.Lookup(ctx, "unknown"); err != nil || referrer != "" || bps != 0 {
		t.Fatalf("unknown code = %q/%d, err %v", referrer, bps, err)
	}

	referrer, bound, err := s.Bind(ctx, "refcode", "u-new", fixedAt)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if !bound || referrer != "u-ref" {
		t.Fatalf("first bind = %q/%v", referrer, bound)
	}
	referrer, bound, err = s.Bind(ctx, "refcode", "u-new", fixedAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("second bind: %v", err)
	}
	if bound || referrer != "u-ref" {
		t.Fatalf("second bind = %q/%v, want bound=false", referrer, bound)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM referral_bindings`); rows != 1 {
		t.Fatalf("binding rows = %d, want 1", rows)
	}
	if referrer, bound, err := s.Bind(ctx, "unknown", "u-other", fixedAt); err != nil || referrer != "" || bound {
		t.Fatalf("bind to an unknown code = %q/%v, err %v", referrer, bound, err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM referral_bindings WHERE referred_user_id = ?`, "u-other"); rows != 0 {
		t.Fatalf("an unknown code wrote a binding")
	}

	commission := api.CommissionRequest{
		ReferrerUserID: "u-ref", ReferredUserID: "u-new", OrderID: "o1",
		BaseMicrocredits: bigOf(1000), ReferenceKey: "order:o1:commission",
	}
	recorded, err := s.Record(ctx, commission)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if !recorded {
		t.Fatal("a fresh commission was reported as a replay")
	}
	recorded, err = s.Record(ctx, commission)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if recorded {
		t.Fatal("the same reference key recorded a second commission")
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM referral_commissions`); rows != 1 {
		t.Fatalf("commission rows = %d, want 1", rows)
	}
	if amount := intValue(t, db, `SELECT amount_microcredits FROM referral_commissions WHERE reference_key = ?`, commission.ReferenceKey); amount != 1000 {
		t.Fatalf("commission amount = %d, want 1000", amount)
	}
	if created := textValue(t, db, `SELECT created_at FROM referral_commissions WHERE reference_key = ?`, commission.ReferenceKey); created != queryTime(fixedAt) {
		t.Fatalf("commission created_at = %q, want the injected clock", created)
	}
}

// TestQuoteSnapshot_RoundTrips is the real-database proof that every new usage
// and pricing snapshot field survives Insert -> Get and Update -> Get. The
// second half reads the raw columns so a field the SQL forgot to write cannot
// pass through an in-memory struct.
func TestQuoteSnapshot_RoundTrips(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	at := fixedAt
	draft := api.Order{
		ID: "snap-1", UserID: "u1", Capability: "text", Status: "reserved",
		BillingMode: "token", UsageAvailable: true,
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(3000), MultiplierBPS: 12000,
		PriceTierID: "tier-a", PriceTierVersion: 7, UserGroup: "pro", PriceCurrency: "USD",
		VideoFormulaTokens: 123, ReferenceVideoDurationMillis: 5000, ReferenceVideoPixels: 921600,
		InputTokens: 11, OutputTokens: 22, CachedTokens: 3, CacheWriteTokens: 4, ActualDurationMillis: 555,
		RefundIdempotencyKey: "refund-key-1", ProviderReqID: "prov-1",
		IdempotencyKey: "k-snap", CreatedAt: at, UpdatedAt: at,
	}
	draft.ReservedMicrocredits = bigOf(4000)
	draft.CurrencyRateMicrocredits = bigOf(720_000)
	draft.InputTokenPriceMicrocredits = bigOf(2)
	draft.OutputTokenPriceMicrocredits = bigOf(8)
	draft.CachedTokenPriceMicrocredits = bigOf(1)
	draft.CacheWriteTokenPriceMicrocredits = bigOf(3)
	draft.UnitPriceMicrocredits = bigOf(9)

	stored, created, err := s.Insert(ctx, draft)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if !created || stored.ID != draft.ID {
		t.Fatalf("insert created=%v id=%q", created, stored.ID)
	}

	loaded, err := s.Get(ctx, draft.ID)
	if err != nil {
		t.Fatalf("get after insert: %v", err)
	}
	if loaded.BillingMode != "token" || !loaded.UsageAvailable {
		t.Fatalf("mode/usage = %q/%v, want token/true", loaded.BillingMode, loaded.UsageAvailable)
	}
	if loaded.PriceTierID != "tier-a" || loaded.PriceTierVersion != 7 || loaded.UserGroup != "pro" || loaded.PriceCurrency != "USD" {
		t.Fatalf("tier snapshot = %q/%d/%q/%q", loaded.PriceTierID, loaded.PriceTierVersion, loaded.UserGroup, loaded.PriceCurrency)
	}
	if loaded.CurrencyRateMicrocredits.Int64() != 720_000 {
		t.Fatalf("currency rate = %s, want 720000", loaded.CurrencyRateMicrocredits.String())
	}
	if loaded.VideoFormulaTokens != 123 || loaded.ReferenceVideoDurationMillis != 5000 || loaded.ReferenceVideoPixels != 921600 {
		t.Fatalf("video reference = %d/%d/%d", loaded.VideoFormulaTokens, loaded.ReferenceVideoDurationMillis, loaded.ReferenceVideoPixels)
	}
	if loaded.InputTokens != 11 || loaded.OutputTokens != 22 || loaded.CachedTokens != 3 || loaded.CacheWriteTokens != 4 || loaded.ActualDurationMillis != 555 {
		t.Fatalf("usage = %d/%d/%d/%d/%d", loaded.InputTokens, loaded.OutputTokens, loaded.CachedTokens, loaded.CacheWriteTokens, loaded.ActualDurationMillis)
	}
	if loaded.RefundIdempotencyKey != "refund-key-1" || loaded.ProviderReqID != "prov-1" {
		t.Fatalf("string snapshot = %q/%q", loaded.RefundIdempotencyKey, loaded.ProviderReqID)
	}
	if loaded.InputTokenPriceMicrocredits.Int64() != 2 || loaded.OutputTokenPriceMicrocredits.Int64() != 8 ||
		loaded.CachedTokenPriceMicrocredits.Int64() != 1 || loaded.CacheWriteTokenPriceMicrocredits.Int64() != 3 ||
		loaded.UnitPriceMicrocredits.Int64() != 9 {
		t.Fatalf("price snapshot = %d/%d/%d/%d/%d",
			loaded.InputTokenPriceMicrocredits.Int64(), loaded.OutputTokenPriceMicrocredits.Int64(),
			loaded.CachedTokenPriceMicrocredits.Int64(), loaded.CacheWriteTokenPriceMicrocredits.Int64(),
			loaded.UnitPriceMicrocredits.Int64())
	}
	if loaded.ReservedMicrocredits.Int64() != 4000 || loaded.ChargeLimitMicrocredits.Int64() != 3000 ||
		!loaded.ChargeLimitSet || loaded.MultiplierBPS != 12000 {
		t.Fatalf("legacy snapshot = reserved %s limit %s set=%v bps=%d",
			loaded.ReservedMicrocredits.String(), loaded.ChargeLimitMicrocredits.String(), loaded.ChargeLimitSet, loaded.MultiplierBPS)
	}

	// Raw columns on the inserted row.
	if got := textValue(t, db, `SELECT billing_mode FROM billing_orders WHERE id = ?`, draft.ID); got != "token" {
		t.Fatalf("stored billing_mode = %q", got)
	}
	if got := intValue(t, db, `SELECT usage_available FROM billing_orders WHERE id = ?`, draft.ID); got != 1 {
		t.Fatalf("stored usage_available = %d, want 1", got)
	}
	if got := textValue(t, db, `SELECT user_group FROM billing_orders WHERE id = ?`, draft.ID); got != "pro" {
		t.Fatalf("stored user_group = %q", got)
	}
	if got := intValue(t, db, `SELECT currency_rate_microcredits FROM billing_orders WHERE id = ?`, draft.ID); got != 720_000 {
		t.Fatalf("stored currency_rate_microcredits = %d", got)
	}
	if got := intValue(t, db, `SELECT unit_price_microcredits FROM billing_orders WHERE id = ?`, draft.ID); got != 9 {
		t.Fatalf("stored unit_price_microcredits = %d", got)
	}
	if got := intValue(t, db, `SELECT reference_video_pixels FROM billing_orders WHERE id = ?`, draft.ID); got != 921600 {
		t.Fatalf("stored reference_video_pixels = %d", got)
	}

	// Update changes every new column; the row must read back with the new
	// values, not the insert defaults.
	updated := loaded
	updated.Status = "settled"
	updated.BillingMode = "fixed"
	updated.UsageAvailable = false
	updated.MultiplierBPS = 9000
	updated.ChargeLimitSet = false
	updated.ChargeLimitMicrocredits = bigOf(0)
	updated.PriceTierID, updated.PriceTierVersion = "tier-b", 8
	updated.UserGroup, updated.PriceCurrency = "team", "EUR"
	updated.CurrencyRateMicrocredits = bigOf(1_000_000)
	updated.VideoFormulaTokens, updated.ReferenceVideoDurationMillis, updated.ReferenceVideoPixels = 456, 6000, 307200
	updated.InputTokens, updated.OutputTokens, updated.CachedTokens, updated.CacheWriteTokens, updated.ActualDurationMillis = 1111, 2222, 333, 444, 9876
	updated.RefundIdempotencyKey = "refund-key-2"
	updated.InputTokenPriceMicrocredits = bigOf(5)
	updated.OutputTokenPriceMicrocredits = bigOf(11)
	updated.CachedTokenPriceMicrocredits = bigOf(2)
	updated.CacheWriteTokenPriceMicrocredits = bigOf(6)
	updated.UnitPriceMicrocredits = bigOf(13)
	updated.ActualMicrocredits = bigOf(777)
	updated.RefundedMicrocredits = bigOf(111)
	updated.SettledAt = fixedAt.Add(time.Minute)
	updated.UpdatedAt = fixedAt.Add(time.Minute)

	if _, err := s.Update(ctx, updated, "reserved"); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, err := s.Get(ctx, draft.ID)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if reloaded.Status != "settled" || reloaded.BillingMode != "fixed" || reloaded.UsageAvailable {
		t.Fatalf("updated header = %q/%q/%v", reloaded.Status, reloaded.BillingMode, reloaded.UsageAvailable)
	}
	if reloaded.MultiplierBPS != 9000 || reloaded.ChargeLimitSet {
		t.Fatalf("updated multiplier/limit flag = %d/%v", reloaded.MultiplierBPS, reloaded.ChargeLimitSet)
	}
	if reloaded.PriceTierID != "tier-b" || reloaded.PriceTierVersion != 8 || reloaded.UserGroup != "team" || reloaded.PriceCurrency != "EUR" {
		t.Fatalf("updated tier snapshot = %q/%d/%q/%q", reloaded.PriceTierID, reloaded.PriceTierVersion, reloaded.UserGroup, reloaded.PriceCurrency)
	}
	if reloaded.CurrencyRateMicrocredits.Int64() != 1_000_000 {
		t.Fatalf("updated currency rate = %s", reloaded.CurrencyRateMicrocredits.String())
	}
	if reloaded.VideoFormulaTokens != 456 || reloaded.ReferenceVideoDurationMillis != 6000 || reloaded.ReferenceVideoPixels != 307200 {
		t.Fatalf("updated video reference = %d/%d/%d", reloaded.VideoFormulaTokens, reloaded.ReferenceVideoDurationMillis, reloaded.ReferenceVideoPixels)
	}
	if reloaded.InputTokens != 1111 || reloaded.OutputTokens != 2222 || reloaded.CachedTokens != 333 || reloaded.CacheWriteTokens != 444 || reloaded.ActualDurationMillis != 9876 {
		t.Fatalf("updated usage = %d/%d/%d/%d/%d", reloaded.InputTokens, reloaded.OutputTokens, reloaded.CachedTokens, reloaded.CacheWriteTokens, reloaded.ActualDurationMillis)
	}
	if reloaded.RefundIdempotencyKey != "refund-key-2" {
		t.Fatalf("updated refund idempotency key = %q", reloaded.RefundIdempotencyKey)
	}
	if reloaded.InputTokenPriceMicrocredits.Int64() != 5 || reloaded.OutputTokenPriceMicrocredits.Int64() != 11 ||
		reloaded.CachedTokenPriceMicrocredits.Int64() != 2 || reloaded.CacheWriteTokenPriceMicrocredits.Int64() != 6 ||
		reloaded.UnitPriceMicrocredits.Int64() != 13 {
		t.Fatalf("updated price snapshot = %d/%d/%d/%d/%d",
			reloaded.InputTokenPriceMicrocredits.Int64(), reloaded.OutputTokenPriceMicrocredits.Int64(),
			reloaded.CachedTokenPriceMicrocredits.Int64(), reloaded.CacheWriteTokenPriceMicrocredits.Int64(),
			reloaded.UnitPriceMicrocredits.Int64())
	}
	if reloaded.ActualMicrocredits.Int64() != 777 || reloaded.RefundedMicrocredits.Int64() != 111 {
		t.Fatalf("updated actual/refunded = %s/%s", reloaded.ActualMicrocredits.String(), reloaded.RefundedMicrocredits.String())
	}
	if !reloaded.SettledAt.Equal(fixedAt.Add(time.Minute)) || !reloaded.UpdatedAt.Equal(fixedAt.Add(time.Minute)) {
		t.Fatalf("updated timestamps = %v/%v", reloaded.SettledAt, reloaded.UpdatedAt)
	}

	// Every new column of the updated row, read straight from SQL.
	var (
		gotMode, gotTier, gotGroup, gotCurrency, gotRefundKey string
		gotUsage, gotBPS, gotActual, gotRefunded              int64
		gotInTokens, gotOutTokens, gotCached, gotCacheWrite   int64
		gotDuration, gotRate, gotVideoTokens                  int64
		gotRefDuration, gotRefPixels                          int64
		gotInPrice, gotOutPrice, gotCachedPrice               int64
		gotCacheWritePrice, gotUnitPrice                      int64
		gotTierVersion                                        int64
	)
	if err := db.QueryRowContext(ctx, `SELECT billing_mode, usage_available, multiplier_basis_points,
		actual_microcredits, refunded_microcredits, input_tokens, output_tokens, cached_tokens,
		cache_write_tokens, actual_duration_ms, refund_idempotency_key, price_tier_id, price_tier_version,
		user_group, price_currency, currency_rate_microcredits, video_formula_tokens,
		reference_video_duration_ms, reference_video_pixels, input_token_price_microcredits,
		output_token_price_microcredits, cached_token_price_microcredits,
		cache_write_token_price_microcredits, unit_price_microcredits
		FROM billing_orders WHERE id = ?`, draft.ID).Scan(
		&gotMode, &gotUsage, &gotBPS, &gotActual, &gotRefunded, &gotInTokens, &gotOutTokens,
		&gotCached, &gotCacheWrite, &gotDuration, &gotRefundKey, &gotTier, &gotTierVersion,
		&gotGroup, &gotCurrency, &gotRate, &gotVideoTokens, &gotRefDuration, &gotRefPixels,
		&gotInPrice, &gotOutPrice, &gotCachedPrice, &gotCacheWritePrice, &gotUnitPrice,
	); err != nil {
		t.Fatalf("read raw snapshot: %v", err)
	}
	if gotMode != "fixed" || gotUsage != 0 || gotBPS != 9000 || gotActual != 777 || gotRefunded != 111 {
		t.Fatalf("raw header = %q/%d/%d/%d/%d", gotMode, gotUsage, gotBPS, gotActual, gotRefunded)
	}
	if gotInTokens != 1111 || gotOutTokens != 2222 || gotCached != 333 || gotCacheWrite != 444 || gotDuration != 9876 {
		t.Fatalf("raw usage = %d/%d/%d/%d/%d", gotInTokens, gotOutTokens, gotCached, gotCacheWrite, gotDuration)
	}
	if gotRefundKey != "refund-key-2" || gotTier != "tier-b" || gotTierVersion != 8 || gotGroup != "team" || gotCurrency != "EUR" {
		t.Fatalf("raw strings = %q/%q/%d/%q/%q", gotRefundKey, gotTier, gotTierVersion, gotGroup, gotCurrency)
	}
	if gotRate != 1_000_000 || gotVideoTokens != 456 || gotRefDuration != 6000 || gotRefPixels != 307200 {
		t.Fatalf("raw video/rate = %d/%d/%d/%d", gotRate, gotVideoTokens, gotRefDuration, gotRefPixels)
	}
	if gotInPrice != 5 || gotOutPrice != 11 || gotCachedPrice != 2 || gotCacheWritePrice != 6 || gotUnitPrice != 13 {
		t.Fatalf("raw prices = %d/%d/%d/%d/%d", gotInPrice, gotOutPrice, gotCachedPrice, gotCacheWritePrice, gotUnitPrice)
	}
}

// newOrderFacade wires the real order facade over the real SQLite store.
func newOrderFacade(t *testing.T, s *S) *billingorder.T {
	t.Helper()
	seq := 0
	inner, err := billingorder.New(billingorder.Deps{
		Orders: s, Ledger: s, Inspector: s,
		Now: fixedClock,
		NewID: func() (string, error) {
			seq++
			return fmt.Sprintf("order-id-%03d", seq), nil
		},
	})
	if err != nil {
		t.Fatalf("order facade: %v", err)
	}
	return inner
}

// TestSettle_RealSQLiteMovesBalanceAndRefundsDifference runs reserve + token
// settle (charge-limit truncation, difference refund) through the real order
// facade and the real migrated SQLite store, then reads back the order row,
// the account row and both ledger rows straight from SQL.
func TestSettle_RealSQLiteMovesBalanceAndRefundsDifference(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	if _, applied, err := s.Apply(ctx, api.LedgerEntry{
		ID: "grant-1", UserID: "u1", EntryType: "admin_grant", ReferenceKey: "seed:grant",
		AmountMicrocredits: bigOf(1_000_000), CreatedAt: fixedAt,
	}, bigOf(1_000_000), bigOf(0)); err != nil || !applied {
		t.Fatalf("seed grant applied=%v err=%v", applied, err)
	}
	inner := newOrderFacade(t, s)
	order, err := inner.Apply(ctx, billingorder.Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "real-settle",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(300),
		InputTokenPriceMicrocredits: bigOf(10), OutputTokenPriceMicrocredits: bigOf(2),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// input 100*10 + output 100*2 = 1200; the limit truncates it to 300 and the
	// 200 difference to the 500 hold is refunded.
	settled, err := inner.Apply(ctx, billingorder.Command{
		Kind: "settle", OrderID: order.ID, InputTokens: 100, OutputTokens: 100,
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 300 ||
		settled.RefundedMicrocredits.Int64() != 200 || settled.InputTokens != 100 || settled.OutputTokens != 100 {
		t.Fatalf("settled = %+v", settled)
	}
	if got := intValue(t, db, `SELECT actual_microcredits FROM billing_orders WHERE id = ?`, order.ID); got != 300 {
		t.Fatalf("stored actual = %d, want 300", got)
	}
	if got := intValue(t, db, `SELECT refunded_microcredits FROM billing_orders WHERE id = ?`, order.ID); got != 200 {
		t.Fatalf("stored refunded = %d, want 200", got)
	}
	if got := textValue(t, db, `SELECT status FROM billing_orders WHERE id = ?`, order.ID); got != "settled" {
		t.Fatalf("stored status = %q, want settled", got)
	}
	if got := intValue(t, db, `SELECT input_tokens FROM billing_orders WHERE id = ?`, order.ID); got != 100 {
		t.Fatalf("stored input_tokens = %d, want 100", got)
	}
	if got := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); got != 1_000_000-300 {
		t.Fatalf("stored available = %d, want %d", got, 1_000_000-300)
	}
	if got := intValue(t, db, `SELECT reserved_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); got != 0 {
		t.Fatalf("stored reserved = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 3 {
		t.Fatalf("ledger rows for the order = %d, want reserve + settle + settle-refund", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":settle-refund"); got != 1 {
		t.Fatalf("settle-refund ledger rows = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":refund"); got != 0 {
		t.Fatalf("whole-refund ledger rows = %d, want 0", got)
	}
	if got := intValue(t, db, `SELECT amount_microcredits FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":settle-refund"); got != 200 {
		t.Fatalf("settle-refund amount = %d, want 200", got)
	}
}

// TestSettle_LegacyUsageMissingFailsClosed pins the legacy-row guard against a
// real migrated SQLite database and a hand-written pre-00006 row: the new
// columns take their documented defaults (billing_mode='token',
// usage_available=false, tokens 0) with no backfill, and a token Settle is
// refused as ErrInvalidRequest without writing any state or ledger row.
func TestSettle_LegacyUsageMissingFailsClosed(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO billing_orders
		(id, user_id, capability, status, multiplier_basis_points, charge_limit_set,
		 charge_limit_microcredits, reserved_microcredits, actual_microcredits, refunded_microcredits,
		 created_at, updated_at)
		VALUES ('legacy-1','u1','text','reserved',10000,FALSE,0,500,0,0,?,?)`,
		queryTime(fixedAt), queryTime(fixedAt))
	seed(t, db, `INSERT INTO credit_accounts (user_id, available_microcredits, reserved_microcredits, version)
		VALUES ('u1', 1000, 500, 1)`)

	// The migration defaults are the proof that an old row is not silently
	// treated as "zero usage": billing_mode is token and usage_available is false.
	if got := textValue(t, db, `SELECT billing_mode FROM billing_orders WHERE id = ?`, "legacy-1"); got != "token" {
		t.Fatalf("legacy billing_mode default = %q, want token", got)
	}
	if got := intValue(t, db, `SELECT usage_available FROM billing_orders WHERE id = ?`, "legacy-1"); got != 0 {
		t.Fatalf("legacy usage_available default = %d, want 0", got)
	}
	if got := intValue(t, db, `SELECT input_tokens + output_tokens + cached_tokens + cache_write_tokens + actual_duration_ms FROM billing_orders WHERE id = ?`, "legacy-1"); got != 0 {
		t.Fatalf("legacy usage columns default = %d, want 0 (no backfill)", got)
	}
	legacy, err := s.Get(ctx, "legacy-1")
	if err != nil {
		t.Fatalf("get legacy: %v", err)
	}
	if legacy.BillingMode != "token" || legacy.UsageAvailable {
		t.Fatalf("legacy row mode/usage = %q/%v, want token/false", legacy.BillingMode, legacy.UsageAvailable)
	}

	inner := newOrderFacade(t, s)
	_, err = inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: legacy.ID, OutputTokens: 100})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("legacy settle err = %v, want ErrInvalidRequest", err)
	}
	if !strings.Contains(err.Error(), "usage") {
		t.Fatalf("legacy settle err = %v, want it to name the missing usage", err)
	}
	after, err := s.Get(ctx, "legacy-1")
	if err != nil {
		t.Fatalf("get after refused settle: %v", err)
	}
	if after.Status != "reserved" || after.ActualMicrocredits.Sign() != 0 || after.RefundedMicrocredits.Sign() != 0 || !after.SettledAt.IsZero() {
		t.Fatalf("a refused legacy settle changed the order: %+v", after)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 0 {
		t.Fatalf("ledger rows after refused legacy settle = %d, want 0", got)
	}
	if got := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); got != 1000 {
		t.Fatalf("available after refused legacy settle = %d, want 1000", got)
	}
	if got := intValue(t, db, `SELECT reserved_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); got != 500 {
		t.Fatalf("reserved after refused legacy settle = %d, want 500", got)
	}
	if got := intValue(t, db, `SELECT usage_available FROM billing_orders WHERE id = ?`, "legacy-1"); got != 0 {
		t.Fatalf("a refused settle backfilled usage_available = %d, want 0", got)
	}

	// Contrast: a new Reserve writes UsageAvailable=true and billing_mode=token,
	// so the same facade can settle it normally.
	fresh, err := inner.Apply(ctx, billingorder.Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "fresh-usage",
		Microcredits: bigOf(100), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve fresh: %v", err)
	}
	loaded, err := s.Get(ctx, fresh.ID)
	if err != nil {
		t.Fatalf("get fresh: %v", err)
	}
	if !loaded.UsageAvailable || loaded.BillingMode != "token" {
		t.Fatalf("fresh reserve mode/usage = %q/%v, want token/true", loaded.BillingMode, loaded.UsageAvailable)
	}
	settled, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: fresh.ID, OutputTokens: 40})
	if err != nil {
		t.Fatalf("settle fresh: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 40 || settled.RefundedMicrocredits.Int64() != 60 {
		t.Fatalf("fresh settled = %+v, want settled at 40 with 60 refunded", settled)
	}
}
