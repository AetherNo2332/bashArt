package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// This file is the real-database half of the payment store's proof. Every test
// opens a migrated SQLite database, drives the store port and reads the rows
// back through SQL. A wrong statement, a missing FOR UPDATE guard or an upsert
// that ignores the partial unique index fails here instead of being papered
// over by a mock.

var fixedClock = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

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
	handle, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle, Now: func() time.Time { return fixedClock }})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, sqlDB
}

// seedProduct inserts one credits catalogue row with the given stock.
func seedProduct(t *testing.T, db *sql.DB, id string, stock int64) {
	t.Helper()
	now := fixedClock.Format(time.RFC3339Nano)
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
		 VALUES (?, ?, 1000000, 100, 'CNY', ?, TRUE, 'credits', 0, 0, 0, ?, ?)`,
		id, id, stock, now, now); err != nil {
		t.Fatalf("seed product %s: %v", id, err)
	}
}

// TestSQLite_ProductReadsTheCatalogueRow proves the product read maps the
// microcredit BIGINT and active boolean back onto the DTO.
func TestSQLite_ProductReadsTheCatalogueRow(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	product, err := s.Product(ctx, "credits-100")
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if product.ID != "credits-100" || product.PriceCents != 100 || product.Stock != 10 ||
		!product.Active || product.Kind != "credits" {
		t.Fatalf("product = %+v", product)
	}
	if product.Microcredits != 1_000_000 {
		t.Fatalf("microcredits = %d", product.Microcredits)
	}

	missing, err := s.Product(ctx, "missing")
	if err != nil {
		t.Fatalf("missing product: %v", err)
	}
	if missing.ID != "" {
		t.Fatalf("missing product echoed id: %+v", missing)
	}
}

// TestSQLite_ListProductsFiltersPaginates proves the administrator catalogue
// read: an empty table is an empty page, the keyword and the active filter both
// apply, the page window is bounded by the filtered count and an out-of-range
// pagination is refused.
func TestSQLite_ListProductsFiltersPaginates(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	empty, err := s.ListProducts(ctx, api.ProductQuery{})
	if err != nil {
		t.Fatalf("empty list: %v", err)
	}
	if empty.Total != 0 || len(empty.Products) != 0 || empty.Page != 1 || empty.PageSize != api.DefaultPageSize {
		t.Fatalf("empty page = %+v", empty)
	}

	seed := func(id, name string, active bool) {
		t.Helper()
		now := fixedClock.Format(time.RFC3339Nano)
		if _, err := db.ExecContext(ctx,
			`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
			 VALUES (?, ?, 1000000, 100, 'CNY', 5, ?, 'credits', 0, 0, 0, ?, ?)`,
			id, name, sqldb.BoolArg(active, sqltext.SQLite), now, now); err != nil {
			t.Fatalf("seed product %s: %v", id, err)
		}
	}
	seed("p-alpha", "Alpha credits", true)
	seed("p-beta", "Beta credits", false)
	seed("p-gamma", "Gamma credits", true)

	all, err := s.ListProducts(ctx, api.ProductQuery{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if all.Total != 3 || len(all.Products) != 3 {
		t.Fatalf("all page = %+v", all)
	}
	if all.Products[0].ID != "p-alpha" || all.Products[2].ID != "p-gamma" {
		t.Fatalf("order = %+v", all.Products)
	}

	activeOnly := true
	active, err := s.ListProducts(ctx, api.ProductQuery{Active: &activeOnly})
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if active.Total != 2 || len(active.Products) != 2 {
		t.Fatalf("active page = %+v", active)
	}
	for _, product := range active.Products {
		if !product.Active {
			t.Fatalf("inactive product in active page: %+v", product)
		}
	}

	inactiveOnly := false
	inactive, err := s.ListProducts(ctx, api.ProductQuery{Active: &inactiveOnly})
	if err != nil {
		t.Fatalf("list inactive: %v", err)
	}
	if inactive.Total != 1 || len(inactive.Products) != 1 || inactive.Products[0].ID != "p-beta" {
		t.Fatalf("inactive page = %+v", inactive)
	}

	keyword, err := s.ListProducts(ctx, api.ProductQuery{Keyword: "amma"})
	if err != nil {
		t.Fatalf("list keyword: %v", err)
	}
	if keyword.Total != 1 || len(keyword.Products) != 1 || keyword.Products[0].ID != "p-gamma" {
		t.Fatalf("keyword page = %+v", keyword)
	}

	second, err := s.ListProducts(ctx, api.ProductQuery{Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if second.Total != 3 || len(second.Products) != 1 || second.Page != 2 || second.PageSize != 2 {
		t.Fatalf("page 2 = %+v", second)
	}
	if second.Products[0].ID != "p-gamma" {
		t.Fatalf("page 2 row = %+v", second.Products)
	}

	beyond, err := s.ListProducts(ctx, api.ProductQuery{Page: 9, PageSize: 2})
	if err != nil {
		t.Fatalf("list beyond last page: %v", err)
	}
	if beyond.Total != 3 || len(beyond.Products) != 0 {
		t.Fatalf("beyond page = %+v", beyond)
	}

	if _, err := s.ListProducts(ctx, api.ProductQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("oversized page_size err = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ListProducts(ctx, api.ProductQuery{Page: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative page err = %v, want ErrInvalidRequest", err)
	}
}

// TestSQLite_CreateReservesStockOnceAndReplaysIdempotently proves one checkout
// reserves one stock unit, and a replay of the same (user, idempotency key)
// returns the stored row without touching the stock a second time.
func TestSQLite_CreateReservesStockOnceAndReplaysIdempotently(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	order := api.PaymentOrder{
		ID:             "order-1",
		UserID:         "u1",
		ProductID:      "credits-100",
		Provider:       "testpay",
		AmountCents:    100,
		Currency:       "CNY",
		Status:         "pending",
		IdempotencyKey: "key-1",
		CreatedAt:      fixedClock,
		UpdatedAt:      fixedClock,
	}
	stored, created, err := s.Create(ctx, order)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !created || !stored.StockReserved {
		t.Fatalf("stored = %+v, created=%v", stored, created)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 9 {
		t.Fatalf("stock after first create = %d, want 9", stock)
	}

	replayed, createdAgain, err := s.Create(ctx, order)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if createdAgain {
		t.Fatalf("replay created a second row")
	}
	if replayed.ID != "order-1" || replayed.StockReserved != stored.StockReserved {
		t.Fatalf("replayed = %+v", replayed)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 9 {
		t.Fatalf("stock after replay = %d, want 9 (no double reserve)", stock)
	}
}

// TestSQLite_AdvanceClosesTheOrderAndReleasesStock proves a pending order moved
// to closed returns its reserved stock unit to the product.
func TestSQLite_AdvanceClosesTheOrderAndReleasesStock(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	order := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := s.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 9 {
		t.Fatalf("stock = %d, want 9", stock)
	}

	closed := order
	closed.Status = "closed"
	closed.StockReserved = false
	closed.UpdatedAt = fixedClock.Add(time.Minute)
	stored, err := s.Advance(ctx, closed, "pending")
	if err != nil {
		t.Fatalf("advance close: %v", err)
	}
	if stored.Status != "closed" || stored.StockReserved {
		t.Fatalf("stored = %+v", stored)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 10 {
		t.Fatalf("stock after close = %d, want 10", stock)
	}

	// A second transition off the pending row is an illegal transition.
	_, err = s.Advance(ctx, closed, "pending")
	if err != api.ErrIllegalTransition {
		t.Fatalf("second transition err = %v, want ErrIllegalTransition", err)
	}
}

// TestSQLite_ExpiredAndActivePayments prove the maintenance selectors: expired
// picks pending rows at or before the cutoff, and active counts pending orders.
func TestSQLite_ExpiredAndActivePayments(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	old := api.PaymentOrder{
		ID: "old-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-31 * time.Minute), UpdatedAt: fixedClock.Add(-31 * time.Minute),
	}
	fresh := api.PaymentOrder{
		ID: "fresh-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-5 * time.Minute), UpdatedAt: fixedClock.Add(-5 * time.Minute),
	}
	for _, draft := range []api.PaymentOrder{old, fresh} {
		if _, _, err := s.Create(ctx, draft); err != nil {
			t.Fatalf("create %s: %v", draft.ID, err)
		}
	}

	if active, err := s.ActivePayments(ctx, "u1"); err != nil || active != 2 {
		t.Fatalf("active = %d, err %v, want 2", active, err)
	}

	expired, err := s.Expired(ctx, fixedClock.Add(-30*time.Minute), 32)
	if err != nil {
		t.Fatalf("expired: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != "old-1" {
		t.Fatalf("expired = %+v, want only old-1", expired)
	}
}

// TestSQLite_PaidOnReturnsOnlyThePaidOrdersOfTheDay proves the reconciliation
// local-to-provider selector: only paid orders of the requested business-day
// window come back; an order paid another day and a still-pending order are
// excluded.
func TestSQLite_PaidOnReturnsOnlyThePaidOrdersOfTheDay(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	paidToday := api.PaymentOrder{
		ID: "today-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-time.Hour), UpdatedAt: fixedClock.Add(-time.Hour),
	}
	if _, _, err := s.Create(ctx, paidToday); err != nil {
		t.Fatalf("create today: %v", err)
	}
	paid := paidToday
	paid.Status = "paid"
	paid.TradeNo = "t-1"
	paid.PaidCents = 100
	paid.ProviderOrderID = "prov-today"
	paid.UpdatedAt = fixedClock
	if _, err := s.Advance(ctx, paid, "pending"); err != nil {
		t.Fatalf("advance today: %v", err)
	}

	otherDay := api.PaymentOrder{
		ID: "other-1", UserID: "u2", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-48 * time.Hour), UpdatedAt: fixedClock.Add(-48 * time.Hour),
	}
	if _, _, err := s.Create(ctx, otherDay); err != nil {
		t.Fatalf("create other: %v", err)
	}
	paidOther := otherDay
	paidOther.Status = "paid"
	paidOther.TradeNo = "t-2"
	paidOther.PaidCents = 100
	paidOther.ProviderOrderID = "prov-other"
	paidOther.UpdatedAt = fixedClock.Add(-24 * time.Hour)
	if _, err := s.Advance(ctx, paidOther, "pending"); err != nil {
		t.Fatalf("advance other: %v", err)
	}

	pending := api.PaymentOrder{
		ID: "pending-1", UserID: "u3", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := s.Create(ctx, pending); err != nil {
		t.Fatalf("create pending: %v", err)
	}

	day := fixedClock.Format("2006-01-02")
	rows, err := s.PaidOn(ctx, day)
	if err != nil {
		t.Fatalf("paid on: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != "today-1" {
		t.Fatalf("rows = %+v, want only today-1", rows)
	}
}

// TestSQLite_RerunReplacesTheDayRun proves a repeated run of the same day starts
// a new attempt on the single row, replaces the item rows and bumps the attempt
// count instead of colliding on the unique day index.
func TestSQLite_RerunReplacesTheDayRun(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	first := api.ReconcileReport{Day: "2026-12-17", RunID: "run-1", Checked: 2, Mismatched: 1,
		Items: []string{"matched|order-1|100 cents", "missing_order||prov-x has no local order"}}
	if err := recordReport(ctx, s, first); err != nil {
		t.Fatalf("record first: %v", err)
	}
	if rows := countItems(t, db, "2026-12-17"); rows != 2 {
		t.Fatalf("first items = %d, want 2", rows)
	}
	if run := runRow(t, db, "2026-12-17"); run.AttemptCount != 1 || run.Status != "done" {
		t.Fatalf("first run = %+v, want attempt 1 done", run)
	}

	second := api.ReconcileReport{Day: "2026-12-17", RunID: "run-2", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents"}}
	if err := recordReport(ctx, s, second); err != nil {
		t.Fatalf("record second: %v", err)
	}
	if rows := countItems(t, db, "2026-12-17"); rows != 1 {
		t.Fatalf("second items = %d, want 1 (old items replaced)", rows)
	}
	if runs := countRuns(t, db, "2026-12-17"); runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
	run := runRow(t, db, "2026-12-17")
	if run.ID != "run-2" || run.AttemptCount != 2 || run.Status != "done" {
		t.Fatalf("rerun row = %+v, want run-2 attempt 2 done", run)
	}
}

// TestSQLite_NotificationInboxUpsertAndDue proves the durable inbox: the first
// failure inserts the row, a second failure updates the same row in place, due
// rows are listed and a processed row drops out of the due list.
func TestSQLite_NotificationInboxUpsertAndDue(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()

	notification := api.Notification{Provider: "testpay", EventID: "evt-1", ProviderOrderID: "order-1"}
	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-1"); err != nil || attempts != 0 {
		t.Fatalf("attempts before = %d, err %v", attempts, err)
	}
	due := fixedClock.Add(15 * time.Second)
	if err := s.RecordNotificationFailure(ctx, "notif-1", notification, 1, due, "first failure", fixedClock); err != nil {
		t.Fatalf("record failure: %v", err)
	}
	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-1"); err != nil || attempts != 1 {
		t.Fatalf("attempts after = %d, err %v", attempts, err)
	}

	// A second failure updates the existing row; it must not insert a second row.
	if err := s.RecordNotificationFailure(ctx, "notif-1", notification, 2, due, "second failure", fixedClock); err != nil {
		t.Fatalf("record second failure: %v", err)
	}
	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-1"); err != nil || attempts != 2 {
		t.Fatalf("attempts after second = %d, err %v", attempts, err)
	}

	// Not due yet: the second-in-the-future row is excluded at now.
	if dueRows, err := s.DueNotifications(ctx, fixedClock, 32); err != nil || len(dueRows) != 0 {
		t.Fatalf("due at now = %d, err %v", len(dueRows), err)
	}
	// Due at the retry instant.
	dueRows, err := s.DueNotifications(ctx, due, 32)
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	if len(dueRows) != 1 || dueRows[0].EventID != "evt-1" || dueRows[0].Attempts != 2 {
		t.Fatalf("due rows = %+v", dueRows)
	}

	if err := s.MarkNotificationProcessed(ctx, "testpay", "evt-1"); err != nil {
		t.Fatalf("mark processed: %v", err)
	}
	if dueRows, err := s.DueNotifications(ctx, due, 32); err != nil || len(dueRows) != 0 {
		t.Fatalf("due after processed = %d, err %v", len(dueRows), err)
	}
}

// TestSQLite_AdvancePersistsPaidAndCreditedTimestampsAndPreservesReplay proves
// the 00049 columns round-trip through Create/Advance/Find and a later advance
// that leaves the timestamps zero keeps the stored values.
func TestSQLite_AdvancePersistsPaidAndCreditedTimestampsAndPreservesReplay(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	order := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := s.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}
	paidAt := fixedClock.Add(5 * time.Minute)
	paid := order
	paid.Status = "paid"
	paid.TradeNo = "t-1"
	paid.PaidCents = 100
	paid.ProviderOrderID = "prov-1"
	paid.UpdatedAt = paidAt
	paid.PaidAt = paidAt
	paid.CreditedAt = paidAt
	stored, err := s.Advance(ctx, paid, "pending")
	if err != nil {
		t.Fatalf("advance paid: %v", err)
	}
	if !stored.PaidAt.Equal(paidAt) || !stored.CreditedAt.Equal(paidAt) {
		t.Fatalf("stored timestamps = %+v", stored)
	}
	found, err := s.Find(ctx, "testpay", "prov-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !found.PaidAt.Equal(paidAt) || !found.CreditedAt.Equal(paidAt) {
		t.Fatalf("round-trip timestamps = %+v", found)
	}

	// A later advance carrying different timestamps keeps the stored ones.
	replayed := stored
	replayed.PaidAt = paidAt.Add(time.Hour)
	replayed.CreditedAt = paidAt.Add(time.Hour)
	replayed.UpdatedAt = fixedClock.Add(10 * time.Minute)
	kept, err := s.Advance(ctx, replayed, "paid")
	if err != nil {
		t.Fatalf("advance replay: %v", err)
	}
	if !kept.PaidAt.Equal(paidAt) || !kept.CreditedAt.Equal(paidAt) {
		t.Fatalf("replay cleared timestamps: %+v", kept)
	}
	found, err = s.Find(ctx, "testpay", "prov-1")
	if err != nil || !found.PaidAt.Equal(paidAt) || !found.CreditedAt.Equal(paidAt) {
		t.Fatalf("stored after replay = %+v err=%v", found, err)
	}
}

// TestSQLite_PaidOnUsesPaidAtBusinessDay proves PaidOn keys on paid_at, not
// updated_at, and falls back to updated_at for rows written before the column.
func TestSQLite_PaidOnUsesPaidAtBusinessDay(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	// paid_at on 2026-12-18 but updated_at two days earlier.
	day := fixedClock.Format("2006-01-02")
	order := api.PaymentOrder{
		ID: "order-paid-at", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-72 * time.Hour), UpdatedAt: fixedClock.Add(-72 * time.Hour),
	}
	if _, _, err := s.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}
	paid := order
	paid.Status = "paid"
	paid.TradeNo = "t-paid-at"
	paid.PaidCents = 100
	paid.ProviderOrderID = "prov-paid-at"
	paid.PaidAt = fixedClock
	paid.CreditedAt = fixedClock
	paid.UpdatedAt = fixedClock.Add(-48 * time.Hour)
	if _, err := s.Advance(ctx, paid, "pending"); err != nil {
		t.Fatalf("advance paid-at: %v", err)
	}

	// Legacy row: paid_at empty, updated_at names the business day.
	legacy := api.PaymentOrder{
		ID: "order-legacy", UserID: "u2", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock.Add(-48 * time.Hour), UpdatedAt: fixedClock.Add(-48 * time.Hour),
	}
	if _, _, err := s.Create(ctx, legacy); err != nil {
		t.Fatalf("create legacy: %v", err)
	}
	legacyPaid := legacy
	legacyPaid.Status = "paid"
	legacyPaid.TradeNo = "t-legacy"
	legacyPaid.PaidCents = 100
	legacyPaid.ProviderOrderID = "prov-legacy"
	legacyPaid.UpdatedAt = fixedClock.AddDate(0, 0, -1)
	if _, err := s.Advance(ctx, legacyPaid, "pending"); err != nil {
		t.Fatalf("advance legacy: %v", err)
	}

	rows, err := s.PaidOn(ctx, day)
	if err != nil {
		t.Fatalf("paid on: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != "order-paid-at" {
		t.Fatalf("paid on %s = %+v, want only order-paid-at (paid_at wins over updated_at)", day, rows)
	}

	// The fallback day only contains the legacy row (paid_at empty -> updated_at).
	legacyDay := fixedClock.AddDate(0, 0, -1).Format("2006-01-02")
	rows, err = s.PaidOn(ctx, legacyDay)
	if err != nil {
		t.Fatalf("paid on legacy day: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != "order-legacy" {
		t.Fatalf("paid on legacy day = %+v, want only order-legacy", rows)
	}
}

// TestSQLite_ListOrdersFiltersPaginatesAndTimeFields proves the admin order
// query: exact status/provider, literal keyword over the four columns (LIKE
// wildcards escaped), time_field ranges, offset paging and invalid-parameter
// rejection.
func TestSQLite_ListOrdersFiltersPaginatesAndTimeFields(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 20)

	created := func(id, userID, provider string, createdAt time.Time) api.PaymentOrder {
		t.Helper()
		order := api.PaymentOrder{
			ID: id, UserID: userID, ProductID: "credits-100", Provider: provider,
			AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
			IdempotencyKey: "key-" + id,
			CreatedAt:      createdAt, UpdatedAt: createdAt,
		}
		if _, _, err := s.Create(ctx, order); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		return order
	}
	pay := func(order api.PaymentOrder, tradeNo, providerOrderID string, updatedAt time.Time) {
		t.Helper()
		paid := order
		paid.Status = "paid"
		paid.TradeNo = tradeNo
		paid.PaidCents = 100
		paid.ProviderOrderID = providerOrderID
		paid.StockReserved = false
		paid.UpdatedAt = updatedAt
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", order.ID, err)
		}
	}
	closeOrder := func(order api.PaymentOrder, updatedAt time.Time) {
		t.Helper()
		closed := order
		closed.Status = "closed"
		closed.StockReserved = false
		closed.UpdatedAt = updatedAt
		if _, err := s.Advance(ctx, closed, "pending"); err != nil {
			t.Fatalf("close %s: %v", order.ID, err)
		}
	}

	day1 := fixedClock.AddDate(0, 0, -2)
	day2 := fixedClock.AddDate(0, 0, -1)
	order1 := created("order-1", "u1", "testpay", day1)
	order2 := created("order-2", "u2", "testpay", day2)
	payWithTimes := order2
	payWithTimes.Status = "paid"
	payWithTimes.TradeNo = "T-abc_100%"
	payWithTimes.PaidCents = 100
	payWithTimes.ProviderOrderID = "prov-order-2"
	payWithTimes.StockReserved = false
	payWithTimes.UpdatedAt = day2
	payWithTimes.PaidAt = fixedClock.AddDate(0, 0, -1)
	payWithTimes.CreditedAt = fixedClock.AddDate(0, 0, -1)
	if _, err := s.Advance(ctx, payWithTimes, "pending"); err != nil {
		t.Fatalf("advance order-2: %v", err)
	}
	order3 := created("order-3", "u1", "otherpay", fixedClock)
	closeOrder(order3, fixedClock)
	// Legacy paid row: paid_at empty, updated_at fixedClock.
	order4 := created("order-4", "u3", "testpay", fixedClock.Add(-time.Hour))
	pay(order4, "t-legacy", "prov-order-4", fixedClock)

	// Exact status and provider filters.
	page, err := s.ListOrders(ctx, api.PaymentOrderQuery{Status: "paid"})
	if err != nil {
		t.Fatalf("list paid: %v", err)
	}
	if page.Total != 2 || page.Page != 1 || page.PageSize != api.DefaultPageSize {
		t.Fatalf("paid page = %+v", page)
	}
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{Provider: "otherpay"})
	if err != nil || page.Total != 1 || page.Orders[0].ID != "order-3" {
		t.Fatalf("provider page = %+v err=%v", page, err)
	}

	// Keyword matches id/provider_order_id/user_id and literal wildcard chars.
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{Keyword: "order-3"})
	if err != nil || page.Total != 1 || page.Orders[0].ID != "order-3" {
		t.Fatalf("keyword id = %+v err=%v", page, err)
	}
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{Keyword: "abc_100%"})
	if err != nil || page.Total != 1 || page.Orders[0].ID != "order-2" {
		t.Fatalf("keyword wildcard literal = %+v err=%v", page, err)
	}
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{Keyword: "abcX100"})
	if err != nil || page.Total != 0 {
		t.Fatalf("keyword wildcard should not match = %+v err=%v", page, err)
	}

	// Pagination: newest created first (order-4/order-3/order-2/order-1).
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{Page: 1, PageSize: 2})
	if err != nil || page.Total != 4 || len(page.Orders) != 2 {
		t.Fatalf("page 1 = %+v err=%v", page, err)
	}
	page2, err := s.ListOrders(ctx, api.PaymentOrderQuery{Page: 2, PageSize: 2})
	if err != nil || page2.Total != 4 || len(page2.Orders) != 2 {
		t.Fatalf("page 2 = %+v err=%v", page2, err)
	}
	if page.Orders[0].ID == page2.Orders[0].ID {
		t.Fatalf("pagination repeated rows: %+v / %+v", page.Orders, page2.Orders)
	}

	// Time fields: created day, paid day (order-2 only; legacy order-4 excluded
	// because its paid_at is empty) and credited day (order-2 only).
	day := fixedClock.Format("2006-01-02")
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{TimeField: "created", From: day, To: day})
	if err != nil || page.Total != 2 || page.Orders[0].ID != "order-3" || page.Orders[1].ID != "order-4" {
		t.Fatalf("created range = %+v err=%v", page, err)
	}
	paidDay := fixedClock.AddDate(0, 0, -1).Format("2006-01-02")
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{TimeField: "paid", From: paidDay, To: paidDay})
	if err != nil || page.Total != 1 || page.Orders[0].ID != "order-2" {
		t.Fatalf("paid range = %+v err=%v", page, err)
	}
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{TimeField: "credited", From: paidDay, To: paidDay})
	if err != nil || page.Total != 1 || page.Orders[0].ID != "order-2" {
		t.Fatalf("credited range = %+v err=%v", page, err)
	}
	page, err = s.ListOrders(ctx, api.PaymentOrderQuery{TimeField: "paid", From: day, To: day})
	if err != nil || page.Total != 0 {
		t.Fatalf("paid range today = %+v err=%v (want empty)", page, err)
	}
	_ = order1

	// Invalid parameters are classified ErrInvalidRequest.
	invalid := []api.PaymentOrderQuery{
		{TimeField: "updated"},
		{Page: -1},
		{PageSize: api.MaxPageSize + 1},
		{From: "2026/12/18"},
		{From: "2026-12-18", To: "2026-12-01"},
	}
	for _, query := range invalid {
		if _, err := s.ListOrders(ctx, query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v err = %v, want ErrInvalidRequest", query, err)
		}
	}
}

// TestSQLite_ListReconciliationsAndItemsFiltersPaginates proves the run and
// item admin reads: day DESC ordering, status/day filters, exact kind filter,
// pagination and invalid-parameter rejection.
func TestSQLite_ListReconciliationsAndItemsFiltersPaginates(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()

	first := api.ReconcileReport{Day: "2026-12-16", RunID: "run-16", Checked: 2, Mismatched: 1,
		Items: []string{"matched|order-1|100 cents", "missing_order||prov-x has no local order"}}
	second := api.ReconcileReport{Day: "2026-12-17", RunID: "run-17", Checked: 3, Mismatched: 2,
		Items: []string{"matched|order-2|100 cents", "missing_order||prov-y has no local order", "amount_mismatch|order-3|local 100, provider 200"}}
	for _, report := range []api.ReconcileReport{first, second} {
		if err := recordReport(ctx, s, report); err != nil {
			t.Fatalf("record %s: %v", report.Day, err)
		}
	}

	page, err := s.ListReconciliations(ctx, api.ReconciliationQuery{})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if page.Total != 2 || len(page.Runs) != 2 || page.Runs[0].Day != "2026-12-17" || page.Runs[1].Day != "2026-12-16" {
		t.Fatalf("runs = %+v, want day DESC", page)
	}
	if page.Runs[0].ID != "run-17" || page.Runs[0].Status != "done" || page.Runs[0].Checked != 3 ||
		page.Runs[0].Mismatched != 2 || !page.Runs[0].CreatedAt.Equal(fixedClock) {
		t.Fatalf("run row = %+v", page.Runs[0])
	}

	// Status and day filters.
	page, err = s.ListReconciliations(ctx, api.ReconciliationQuery{Status: "running"})
	if err != nil || page.Total != 0 {
		t.Fatalf("status running = %+v err=%v", page, err)
	}
	page, err = s.ListReconciliations(ctx, api.ReconciliationQuery{From: "2026-12-17", To: "2026-12-17"})
	if err != nil || page.Total != 1 || page.Runs[0].ID != "run-17" {
		t.Fatalf("day filter = %+v err=%v", page, err)
	}
	// Pagination.
	page, err = s.ListReconciliations(ctx, api.ReconciliationQuery{Page: 2, PageSize: 1})
	if err != nil || page.Total != 2 || len(page.Runs) != 1 || page.Runs[0].Day != "2026-12-16" {
		t.Fatalf("paged runs = %+v err=%v", page, err)
	}

	// Items of run-17: all three, then exact kind filter and pagination.
	items, err := s.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-17"})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	if items.Total != 3 || len(items.Items) != 3 || items.Items[0].RunID != "run-17" || items.Items[0].PaymentOrderID != "order-2" {
		t.Fatalf("items = %+v", items)
	}
	filtered, err := s.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-17", Result: "missing_order"})
	if err != nil || filtered.Total != 1 || filtered.Items[0].Kind != "missing_order" {
		t.Fatalf("filtered items = %+v err=%v", filtered, err)
	}
	paged, err := s.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-17", Page: 2, PageSize: 2})
	if err != nil || paged.Total != 3 || len(paged.Items) != 1 || paged.Items[0].Kind != "amount_mismatch" {
		t.Fatalf("paged items = %+v err=%v", paged, err)
	}

	// Invalid parameters.
	if _, err := s.ListReconciliations(ctx, api.ReconciliationQuery{From: "bad"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad run date err = %v", err)
	}
	if _, err := s.ListReconciliations(ctx, api.ReconciliationQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("oversize run page err = %v", err)
	}
	if _, err := s.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: " "}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing run id err = %v", err)
	}
	if _, err := s.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-17", Page: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative item page err = %v", err)
	}
}

// TestSQLite_ExportMethodsReuseFiltersAndStayBounded proves the CSV export
// seams reuse the same filters as the paged reads and never return more than
// MaxExportRows: a status-filtered order export matches only paid orders, a
// day-filtered run export matches the matching run, and an item export honors
// the run and kind filters.
func TestSQLite_ExportMethodsReuseFiltersAndStayBounded(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	mkPending := func(id, userID string, createdAt time.Time) api.PaymentOrder {
		t.Helper()
		order := api.PaymentOrder{
			ID: id, UserID: userID, ProductID: "credits-100", Provider: "testpay",
			AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
			IdempotencyKey: "key-" + id, CreatedAt: createdAt, UpdatedAt: createdAt,
		}
		if _, _, err := s.Create(ctx, order); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		return order
	}
	pay := func(order api.PaymentOrder, tradeNo, providerOrderID string, paidAt time.Time) {
		t.Helper()
		paid := order
		paid.Status = "paid"
		paid.TradeNo = tradeNo
		paid.PaidCents = 100
		paid.ProviderOrderID = providerOrderID
		paid.StockReserved = false
		paid.UpdatedAt = paidAt
		paid.PaidAt = paidAt
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", order.ID, err)
		}
	}

	old := mkPending("order-1", "u1", fixedClock.Add(-48*time.Hour))
	fresh := mkPending("order-2", "u2", fixedClock.Add(-time.Hour))
	pay(old, "t-1", "prov-1", fixedClock.Add(-48*time.Hour))
	pay(fresh, "t-2", "prov-2", fixedClock)

	if err := recordReport(ctx, s, api.ReconcileReport{
		Day: fixedClock.AddDate(0, 0, -1).Format("2006-01-02"), RunID: "run-old",
		Checked: 1, Mismatched: 0, Items: []string{"matched|order-1|100 cents"},
	}); err != nil {
		t.Fatalf("record old run: %v", err)
	}
	if err := recordReport(ctx, s, api.ReconcileReport{
		Day: fixedClock.Format("2006-01-02"), RunID: "run-today",
		Checked: 1, Mismatched: 1,
		Items: []string{"missing_order||prov-x has no local order"},
	}); err != nil {
		t.Fatalf("record today run: %v", err)
	}

	// Orders export: paid only, bounded, newest first.
	orders, err := s.ExportOrders(ctx, api.PaymentOrderQuery{Status: "paid"}, api.MaxExportRows+1)
	if err != nil {
		t.Fatalf("export orders: %v", err)
	}
	if len(orders) != 2 || len(orders) > api.MaxExportRows {
		t.Fatalf("exported orders = %+v, want 2 paid and bounded", orders)
	}
	if orders[0].ID != "order-2" || orders[1].ID != "order-1" {
		t.Fatalf("export order order = %+v, want newest first", orders)
	}

	// Runs export: day filter, bounded.
	day := fixedClock.Format("2006-01-02")
	runs, err := s.ExportReconciliations(ctx, api.ReconciliationQuery{From: day, To: day}, api.MaxExportRows+1)
	if err != nil {
		t.Fatalf("export runs: %v", err)
	}
	if len(runs) != 1 || runs[0].ID != "run-today" || len(runs) > api.MaxExportRows {
		t.Fatalf("exported runs = %+v", runs)
	}

	// Items export: required run id, kind filter, bounded.
	items, err := s.ExportReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-today"}, api.MaxExportRows+1)
	if err != nil {
		t.Fatalf("export items: %v", err)
	}
	if len(items) != 1 || items[0].Kind != "missing_order" || len(items) > api.MaxExportRows {
		t.Fatalf("exported items = %+v", items)
	}
	filtered, err := s.ExportReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: "run-today", Result: "matched"}, api.MaxExportRows+1)
	if err != nil {
		t.Fatalf("export filtered items: %v", err)
	}
	if len(filtered) != 0 {
		t.Fatalf("filtered items = %+v, want empty", filtered)
	}
	if _, err := s.ExportReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: " "}, api.MaxExportRows+1); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing run id err = %v, want ErrInvalidRequest", err)
	}

	// FindReconciliationRun resolves the header by identity and reports a missing
	// row as the zero run.
	run, err := s.FindReconciliationRun(ctx, "run-today")
	if err != nil {
		t.Fatalf("find run: %v", err)
	}
	if run.ID != "run-today" || run.Day != day || run.Status != "done" || run.Checked != 1 || run.Mismatched != 1 {
		t.Fatalf("found run = %+v", run)
	}
	missingRun, err := s.FindReconciliationRun(ctx, "run-missing")
	if err != nil {
		t.Fatalf("find missing run: %v", err)
	}
	if missingRun.ID != "" {
		t.Fatalf("missing run echoed id: %+v", missingRun)
	}

	// The export limit is a hard row bound: a smaller limit truncates, while the
	// probe window still returns more than MaxExportRows rows so the records
	// facade can refuse the over-cap export.
	limited, err := s.ExportOrders(ctx, api.PaymentOrderQuery{Status: "paid"}, 1)
	if err != nil {
		t.Fatalf("export orders with limit 1: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != "order-2" {
		t.Fatalf("limited orders = %+v, want only the newest paid order", limited)
	}
}

// TestSQLite_ExportOrdersProbeWindow proves an export bounded by
// MaxExportRows+1 rows returns the full probe window (one more than the cap) so
// the records facade can refuse the over-cap export instead of silently
// truncating it.
func TestSQLite_ExportOrdersProbeWindow(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	const total = api.MaxExportRows + 1
	at := fixedClock.Format(time.RFC3339Nano)
	// One recursive INSERT keeps the oversized fixture cheap even under -race.
	if _, err := db.ExecContext(ctx,
		`WITH RECURSIVE seq(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM seq WHERE n < ?)
		 INSERT INTO payment_orders (id, user_id, product_id, provider, amount_cents, currency, status, created_at, updated_at)
		 SELECT printf('order-%05d', n), 'u1', 'credits-100', 'testpay', 100, 'CNY', 'paid', ?, ? FROM seq`,
		total-1, at, at); err != nil {
		t.Fatalf("bulk insert orders: %v", err)
	}

	orders, err := s.ExportOrders(ctx, api.PaymentOrderQuery{Status: "paid"}, api.MaxExportRows+1)
	if err != nil {
		t.Fatalf("export probe: %v", err)
	}
	if len(orders) != total {
		t.Fatalf("probe export returned %d rows, want %d", len(orders), total)
	}
	// The default (non-positive) limit applies the same probe window.
	orders, err = s.ExportOrders(ctx, api.PaymentOrderQuery{Status: "paid"}, 0)
	if err != nil {
		t.Fatalf("export default probe: %v", err)
	}
	if len(orders) != total {
		t.Fatalf("default probe export returned %d rows, want %d", len(orders), total)
	}
}

// TestSQLite_OrderPrincipalReadsAggregateOnlyPaidOrders proves the D-5 read-only
// principal projection: by-buyer sums the paid_cents of paid orders, by-order
// returns each paid order's collected principal; pending/closed rows and
// unknown ids carry no entry, an empty batch returns an empty map and an
// over-cap batch is refused.
func TestSQLite_OrderPrincipalReadsAggregateOnlyPaidOrders(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 20)

	mkPending := func(id, userID string, createdAt time.Time) api.PaymentOrder {
		t.Helper()
		order := api.PaymentOrder{
			ID: id, UserID: userID, ProductID: "credits-100", Provider: "testpay",
			AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
			IdempotencyKey: "key-" + id, CreatedAt: createdAt, UpdatedAt: createdAt,
		}
		if _, _, err := s.Create(ctx, order); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		return order
	}
	pay := func(order api.PaymentOrder, tradeNo, providerOrderID string, paidCents int64, paidAt time.Time) {
		t.Helper()
		paid := order
		paid.Status = "paid"
		paid.TradeNo = tradeNo
		paid.PaidCents = paidCents
		paid.ProviderOrderID = providerOrderID
		paid.StockReserved = false
		paid.UpdatedAt = paidAt
		paid.PaidAt = paidAt
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", order.ID, err)
		}
	}
	closeOrder := func(order api.PaymentOrder, updatedAt time.Time) {
		t.Helper()
		closed := order
		closed.Status = "closed"
		closed.StockReserved = false
		closed.UpdatedAt = updatedAt
		if _, err := s.Advance(ctx, closed, "pending"); err != nil {
			t.Fatalf("close %s: %v", order.ID, err)
		}
	}

	o1 := mkPending("order-1", "u1", fixedClock.Add(-time.Hour))
	o2 := mkPending("order-2", "u1", fixedClock)
	o3 := mkPending("order-3", "u2", fixedClock)
	mkPending("order-4", "u1", fixedClock)
	o5 := mkPending("order-5", "u3", fixedClock)
	pay(o1, "t-1", "prov-1", 100, fixedClock.Add(-time.Hour))
	pay(o2, "t-2", "prov-2", 50, fixedClock)
	pay(o3, "t-3", "prov-3", 200, fixedClock)
	closeOrder(o5, fixedClock)
	// o4 stays pending, o5 closed: neither contributes principal.

	byUser, err := s.OrderPrincipalByUserIDs(ctx, []string{"u1", "u2", "u3", "missing"})
	if err != nil {
		t.Fatalf("by user ids: %v", err)
	}
	if byUser["u1"] != 150 || byUser["u2"] != 200 {
		t.Fatalf("by user = %+v, want u1=150 u2=200", byUser)
	}
	if _, ok := byUser["u3"]; ok {
		t.Fatalf("closed buyer u3 must have no entry: %+v", byUser)
	}
	if _, ok := byUser["missing"]; ok {
		t.Fatalf("unknown buyer must have no entry: %+v", byUser)
	}

	byOrder, err := s.OrderPrincipalByIDs(ctx, []string{"order-1", "order-2", "order-3", "order-4", "order-5", "missing"})
	if err != nil {
		t.Fatalf("by order ids: %v", err)
	}
	if byOrder["order-1"] != 100 || byOrder["order-2"] != 50 || byOrder["order-3"] != 200 {
		t.Fatalf("by order = %+v", byOrder)
	}
	if _, ok := byOrder["order-4"]; ok {
		t.Fatalf("pending order must have no entry: %+v", byOrder)
	}
	if _, ok := byOrder["order-5"]; ok {
		t.Fatalf("closed order must have no entry: %+v", byOrder)
	}

	// Empty batches return an empty map without reading the rows.
	emptyByUser, err := s.OrderPrincipalByUserIDs(ctx, nil)
	if err != nil || len(emptyByUser) != 0 {
		t.Fatalf("empty by user = %+v, err %v", emptyByUser, err)
	}
	emptyByOrder, err := s.OrderPrincipalByIDs(ctx, []string{})
	if err != nil || len(emptyByOrder) != 0 {
		t.Fatalf("empty by order = %+v, err %v", emptyByOrder, err)
	}

	// A batch above the cap is refused instead of building an unbounded IN query.
	oversized := make([]string, api.MaxPrincipalLookupIDs+1)
	for i := range oversized {
		oversized[i] = "order-" + strconv.Itoa(i)
	}
	if _, err := s.OrderPrincipalByIDs(ctx, oversized); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("oversized batch err = %v, want ErrLimitExceeded", err)
	}
}

// TestSQLite_OrderProductNameSnapshotRoundTrips proves the P2 order-line name
// copied at checkout survives insert/read back through the store.
func TestSQLite_OrderProductNameSnapshotRoundTrips(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	order := api.PaymentOrder{
		ID:             "order-1",
		UserID:         "u1",
		ProductID:      "credits-100",
		ProductName:    "Starter Pack",
		Provider:       "testpay",
		AmountCents:    100,
		Currency:       "CNY",
		Status:         "pending",
		StockReserved:  true,
		IdempotencyKey: "key-1",
		CreatedAt:      fixedClock,
		UpdatedAt:      fixedClock,
	}
	if _, _, err := s.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}
	stored, err := s.FindByID(ctx, "order-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if stored.ProductName != "Starter Pack" {
		t.Fatalf("ProductName = %q, want snapshot round-trip", stored.ProductName)
	}
}

// TestSQLite_ReconciliationRunProviderRoundTrips proves the P4 provider
// dimension persists on the run header and filters the administrator list.
func TestSQLite_ReconciliationRunProviderRoundTrips(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()

	first := api.ReconcileReport{
		Day: "2026-12-17", RunID: "run-1", Provider: "testpay",
		Checked: 1, Mismatched: 0, Items: []string{"matched|order-1|100 cents"},
	}
	second := api.ReconcileReport{
		Day: "2026-12-18", RunID: "run-2", Provider: "otherpay",
		Checked: 1, Mismatched: 0, Items: []string{"matched|order-2|100 cents"},
	}
	if err := recordReport(ctx, s, first); err != nil {
		t.Fatalf("record first: %v", err)
	}
	if err := recordReport(ctx, s, second); err != nil {
		t.Fatalf("record second: %v", err)
	}

	run, err := s.FindReconciliationRun(ctx, "run-1")
	if err != nil {
		t.Fatalf("find run: %v", err)
	}
	if run.Provider != "testpay" {
		t.Fatalf("run Provider = %q, want testpay", run.Provider)
	}

	page, err := s.ListReconciliations(ctx, api.ReconciliationQuery{Provider: "testpay"})
	if err != nil {
		t.Fatalf("list filtered: %v", err)
	}
	if page.Total != 1 || page.Runs[0].ID != "run-1" {
		t.Fatalf("filtered runs = %+v, want only run-1", page.Runs)
	}
	page, err = s.ListReconciliations(ctx, api.ReconciliationQuery{Provider: "otherpay"})
	if err != nil {
		t.Fatalf("list other: %v", err)
	}
	if page.Total != 1 || page.Runs[0].ID != "run-2" {
		t.Fatalf("filtered runs = %+v, want only run-2", page.Runs)
	}
}

// TestSQLite_ProductDurationModeRoundTrips proves the P7 duration_mode column
// reads back as written, and a legacy row without the column value defaults to
// the days shape.
func TestSQLite_ProductDurationModeRoundTrips(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	now := fixedClock.Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, duration_mode, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
		 VALUES (?, ?, 0, 100, 'CNY', 5, TRUE, 'storage', ?, 107374182400, 0, 0, ?, ?)`,
		"storage-permanent", "permanent pack", api.DurationModePermanent, now, now); err != nil {
		t.Fatalf("seed permanent product: %v", err)
	}

	permanent, err := s.Product(ctx, "storage-permanent")
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if permanent.DurationMode != api.DurationModePermanent {
		t.Fatalf("DurationMode = %q, want permanent", permanent.DurationMode)
	}

	// Legacy row: the seed insert omits duration_mode, so the column default
	// lands as the legacy days shape.
	seedProduct(t, db, "credits-100", 10)
	legacy, err := s.Product(ctx, "credits-100")
	if err != nil {
		t.Fatalf("legacy product: %v", err)
	}
	if legacy.DurationMode != api.DurationModeDays {
		t.Fatalf("legacy DurationMode = %q, want days", legacy.DurationMode)
	}
}

// TestSQLite_AdvanceRefundedPersistsRefundFacts proves the refund terminal
// write: a paid order moves paid -> refunding -> refunded, the refunded_at/by/
// reason facts persist and round-trip, the stored paid timestamp is preserved,
// and a second terminal transition off the refunded row is an illegal
// transition. This locks the 00097 columns' read/write mapping (data fact, not
// a behavior count).
func TestSQLite_AdvanceRefundedPersistsRefundFacts(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedProduct(t, db, "credits-100", 10)

	order := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := s.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}
	paid := order
	paid.Status = "paid"
	paid.PaidCents = 100
	paid.PaidAt = fixedClock
	paid.StockReserved = false
	paid.UpdatedAt = fixedClock
	if _, err := s.Advance(ctx, paid, "pending"); err != nil {
		t.Fatalf("advance paid: %v", err)
	}

	refunding := paid
	refunding.Status = "refunding"
	refunding.UpdatedAt = fixedClock.Add(time.Minute)
	if _, err := s.AdvanceThen(ctx, refunding, "paid", nil); err != nil {
		t.Fatalf("advance refunding: %v", err)
	}

	finished := refunding
	finished.Status = "refunded"
	finished.RefundedAt = fixedClock.Add(2 * time.Minute)
	finished.RefundedBy = "admin-1"
	finished.RefundReason = "operator reversal"
	finished.UpdatedAt = fixedClock.Add(2 * time.Minute)
	stored, err := s.AdvanceRefunded(ctx, finished, "refunding", nil)
	if err != nil {
		t.Fatalf("advance refunded: %v", err)
	}
	if stored.Status != "refunded" || stored.RefundedBy != "admin-1" ||
		stored.RefundReason != "operator reversal" || stored.RefundedAt.IsZero() {
		t.Fatalf("stored = %+v", stored)
	}

	found, err := s.FindByID(ctx, "order-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if found.Status != "refunded" || found.RefundedBy != "admin-1" ||
		found.RefundReason != "operator reversal" || found.PaidAt.IsZero() {
		t.Fatalf("round-trip = %+v", found)
	}

	var refundedAt, refundedBy, refundReason string
	if err := db.QueryRowContext(ctx,
		`SELECT refunded_at, refunded_by, refund_reason FROM payment_orders WHERE id = 'order-1'`).
		Scan(&refundedAt, &refundedBy, &refundReason); err != nil {
		t.Fatalf("sql read: %v", err)
	}
	if refundedAt == "" || refundedBy != "admin-1" || refundReason != "operator reversal" {
		t.Fatalf("sql refund facts = at %q by %q reason %q", refundedAt, refundedBy, refundReason)
	}

	// A second terminal transition off the refunded row is an illegal transition.
	_, err = s.AdvanceRefunded(ctx, finished, "refunding", nil)
	if !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("second transition err = %v, want ErrIllegalTransition", err)
	}
}

func stockOf(t *testing.T, db *sql.DB, productID string) int64 {
	t.Helper()
	var stock int64
	if err := db.QueryRowContext(context.Background(), `SELECT stock FROM topup_products WHERE id = ?`, productID).Scan(&stock); err != nil {
		t.Fatalf("read stock: %v", err)
	}
	return stock
}

func countItems(t *testing.T, db *sql.DB, day string) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM payment_reconciliation_items WHERE run_id IN (SELECT id FROM payment_reconciliation_runs WHERE day = ?)`, day).Scan(&total); err != nil {
		t.Fatalf("count items: %v", err)
	}
	return total
}

func countRuns(t *testing.T, db *sql.DB, day string) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM payment_reconciliation_runs WHERE day = ?`, day).Scan(&total); err != nil {
		t.Fatalf("count runs: %v", err)
	}
	return total
}

// recordReport drives the claim/finish state machine for a successful run, so
// tests that only need a stored run do not repeat the claim boilerplate.
func recordReport(ctx context.Context, s *S, report api.ReconcileReport) error {
	claim, err := s.ClaimReconciliation(ctx, report.Day, report.Provider, report.RunID)
	if err != nil {
		return err
	}
	return s.FinishReconciliation(ctx, claim, report, nil)
}

// runRow reads the stored header for one day straight from SQL, so the
// state-machine tests can assert the lifecycle columns the store writes.
func runRow(t *testing.T, db *sql.DB, day string) api.ReconciliationRun {
	t.Helper()
	var run api.ReconciliationRun
	var startedAt, leaseExpiresAt, finishedAt, createdAt string
	if err := db.QueryRowContext(context.Background(),
		`SELECT id, day, provider, status, checked, mismatched, attempt_count, started_at, lease_expires_at, finished_at, failure_code, failure_summary, created_at
		 FROM payment_reconciliation_runs WHERE day = ?`, day).
		Scan(&run.ID, &run.Day, &run.Provider, &run.Status, &run.Checked, &run.Mismatched,
			&run.AttemptCount, &startedAt, &leaseExpiresAt, &finishedAt, &run.FailureCode, &run.FailureSummary, &createdAt); err != nil {
		t.Fatalf("read run row %s: %v", day, err)
	}
	var err error
	if run.StartedAt, err = sqldb.ParseTimeText(startedAt); err != nil {
		t.Fatalf("parse started_at: %v", err)
	}
	if run.LeaseExpiresAt, err = sqldb.ParseTimeText(leaseExpiresAt); err != nil {
		t.Fatalf("parse lease_expires_at: %v", err)
	}
	if run.FinishedAt, err = sqldb.ParseTimeText(finishedAt); err != nil {
		t.Fatalf("parse finished_at: %v", err)
	}
	if run.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		t.Fatalf("parse created_at: %v", err)
	}
	return run
}
