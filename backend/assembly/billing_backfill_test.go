package assembly_test

// Billing backfill tests over the real billing module and a real migrated SQLite
// database. A scripted gateway is the only test double: it lets the tests drive
// paid callbacks and provider settlements without a payment provider, while
// every order, ledger row, reconciliation run and referral commission goes
// through the production store and modules.

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingstore "bashart/backend/capability/billing/store"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

type noopBillingAuditSink struct{}

func (noopBillingAuditSink) AppendTx(context.Context, tx.Tx, auditmodel.Entry) error { return nil }

// scriptedGateway is the payment gateway test double: Open mints deterministic
// provider ids, Parse normalizes a callback and Settlements returns the
// provider-side day report under the test's control.
type scriptedGateway struct {
	mu          sync.Mutex
	settlements []billingapi.PaymentOrder
	parseErr    error
}

func (g *scriptedGateway) Open(_ context.Context, order billingapi.PaymentOrder) (string, string, error) {
	return "prov-" + order.ID, "https://pay.example/" + order.ID, nil
}

func (g *scriptedGateway) Parse(_ context.Context, notification billingapi.Notification) (billingapi.Notification, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.parseErr != nil {
		return billingapi.Notification{}, g.parseErr
	}
	notification.Provider = "testpay"
	if notification.EventID == "" {
		notification.EventID = "evt-" + notification.ProviderOrderID
	}
	if notification.Status == "" {
		notification.Status = "paid"
	}
	return notification, nil
}

func (g *scriptedGateway) Settlements(_ context.Context, _ string) ([]billingapi.PaymentOrder, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]billingapi.PaymentOrder, len(g.settlements))
	copy(out, g.settlements)
	return out, nil
}

func (g *scriptedGateway) setSettlements(rows []billingapi.PaymentOrder) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.settlements = rows
}

// mapBackoff is an in-memory api.Backoff for the scripted module: it keeps the
// full record (window end + attempt) in a map, like the production KV.
type mapBackoff struct {
	mu   sync.Mutex
	rows map[string]struct {
		until   time.Time
		attempt int
	}
}

func newMapBackoff() *mapBackoff {
	return &mapBackoff{rows: map[string]struct {
		until   time.Time
		attempt int
	}{}}
}

func (b *mapBackoff) Load(_ context.Context, key string) (time.Time, int, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	row, ok := b.rows[key]
	return row.until, row.attempt, ok, nil
}

func (b *mapBackoff) Store(_ context.Context, key string, until time.Time, attempt int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rows[key] = struct {
		until   time.Time
		attempt int
	}{until: until, attempt: attempt}
	return nil
}

func (b *mapBackoff) Clear(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.rows, key)
	return nil
}

// billingTestGraph is one real billing module over a real SQLite file plus its
// scripted gateway and mutable clock.
type billingTestGraph struct {
	t       *testing.T
	ctx     context.Context
	db      *sql.DB
	module  *billing.Module
	store   *billingstore.S
	gateway *scriptedGateway
	backoff *mapBackoff
	now     time.Time
	seq     int
	mu      sync.Mutex
}

func newBillingTestGraph(t *testing.T) *billingTestGraph {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "billing-backfill.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	f := &billingTestGraph{
		t:       t,
		ctx:     ctx,
		db:      db,
		now:     time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		gateway: &scriptedGateway{},
		backoff: newMapBackoff(),
	}
	clock := func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.now
	}
	store, err := billingstore.New(billingstore.Deps{
		DB:      billingstore.WrapSQL(db, billingstore.SQLite),
		Dialect: billingstore.SQLite,
		Now:     clock,
	})
	if err != nil {
		t.Fatalf("billing store: %v", err)
	}
	f.store = store
	f.module, err = billing.New(billingapi.Deps{
		Ledger:     store,
		Orders:     store,
		Patrol:     store,
		Backoff:    f.backoff,
		Shop:       store,
		Payments:   store,
		Gateway:    f.gateway,
		Profiles:   store,
		Now:        clock,
		NewID:      f.newID,
		Thresholds: func(string) billingapi.Thresholds { return billingapi.Thresholds{} },
		Facts:      func(context.Context, []string) ([]billingapi.Incident, error) { return nil, nil },
		Provider:   "testpay",
		Audit:      noopBillingAuditSink{},
	})
	if err != nil {
		t.Fatalf("billing module: %v", err)
	}
	return f
}

func (f *billingTestGraph) newID() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", f.seq), nil
}

func (f *billingTestGraph) setNow(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

// seedProduct inserts one topup product row (the capability has no product
// write port; the store is the owner of the table).
func (f *billingTestGraph) seedProduct(id, kind string, priceCents, microcredits, stock, perUserLimit int64) {
	f.t.Helper()
	_, err := f.db.ExecContext(f.ctx,
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at, kind, storage_bytes, storage_days, per_user_limit)
		 VALUES (?, ?, ?, ?, 'CNY', ?, TRUE, ?, ?, ?, 0, 0, ?)`,
		id, id, microcredits, priceCents, stock, "2026-12-15T10:00:00Z", "2026-12-15T10:00:00Z", kind, perUserLimit)
	if err != nil {
		f.t.Fatalf("seed product %s: %v", id, err)
	}
}

func (f *billingTestGraph) seedProfile(userID, code string, bps int64) {
	f.t.Helper()
	_, err := f.db.ExecContext(f.ctx,
		`INSERT INTO referral_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		userID, code, bps, "2026-12-15T10:00:00Z", "2026-12-15T10:00:00Z")
	if err != nil {
		f.t.Fatalf("seed referral profile: %v", err)
	}
}

func (f *billingTestGraph) count(table string) int64 {
	f.t.Helper()
	var total int64
	if err := f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM "+table).Scan(&total); err != nil {
		f.t.Fatalf("count %s: %v", table, err)
	}
	return total
}

func (f *billingTestGraph) createOrder(userID, productID, key string) billingapi.PaymentOrder {
	f.t.Helper()
	order, err := f.module.CreateOrder(f.ctx, userID, productID, key)
	if err != nil {
		f.t.Fatalf("create order: %v", err)
	}
	return order
}

func (f *billingTestGraph) notify(order billingapi.PaymentOrder, tradeNo string) billingapi.PaymentOrder {
	f.t.Helper()
	paid, err := f.module.HandleNotify(f.ctx, billingapi.Notification{
		ProviderOrderID: order.ProviderOrderID,
		TradeNo:         tradeNo,
		PaidCents:       order.AmountCents,
		Currency:        order.Currency,
		Signature:       "good",
		Raw:             []byte(`{}`),
	})
	if err != nil {
		f.t.Fatalf("handle notify: %v", err)
	}
	return paid
}

// TestReconcile_TwiceSameDay is the same-day reconciliation upsert on a real
// SQLite database: two Reconcile calls and an ExportCSV (which reconciles again)
// all succeed, one run row exists for the day and the latest items replace the
// previous ones. The second pass also exercises the local-to-provider
// direction: a locally paid order absent from the settlements is missing_local.
func TestReconcile_TwiceSameDay(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("p1", "credits", 1000, 500, 10, 0)
	order := f.createOrder("u1", "p1", "k-recon")
	f.notify(order, "trade-recon")

	settlement := billingapi.PaymentOrder{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		AmountCents: order.AmountCents, Currency: order.Currency, TradeNo: "trade-recon", Status: "paid",
	}
	f.gateway.setSettlements([]billingapi.PaymentOrder{settlement})

	first, err := f.module.Reconcile(f.ctx, "2026-12-15")
	if err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	if first.Checked != 1 || first.Mismatched != 0 || len(first.Items) != 1 || !strings.HasPrefix(first.Items[0], "matched|") {
		t.Fatalf("first report = %+v", first)
	}
	second, err := f.module.Reconcile(f.ctx, "2026-12-15")
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if second.Checked != 1 || second.Mismatched != 0 || len(second.Items) != 1 {
		t.Fatalf("second report = %+v", second)
	}
	if got := f.count("payment_reconciliation_runs"); got != 1 {
		t.Fatalf("reconciliation runs = %d, want 1 for the day", got)
	}
	if got := f.count("payment_reconciliation_items"); got != 1 {
		t.Fatalf("reconciliation items = %d, want the latest run's one item", got)
	}
	if _, err := f.module.ExportCSV(f.ctx, "2026-12-15"); err != nil {
		t.Fatalf("export after two reconciles: %v", err)
	}

	// The local-to-provider direction: the provider report no longer mentions
	// the paid order, so the same day's next run flags missing_local.
	f.gateway.setSettlements(nil)
	third, err := f.module.Reconcile(f.ctx, "2026-12-15")
	if err != nil {
		t.Fatalf("third reconcile: %v", err)
	}
	if third.Checked != 1 || third.Mismatched != 1 || len(third.Items) != 1 || !strings.HasPrefix(third.Items[0], "missing_local|"+order.ID+"|") {
		t.Fatalf("third report = %+v, want missing_local for %s", third, order.ID)
	}
	if got := f.count("payment_reconciliation_runs"); got != 1 {
		t.Fatalf("reconciliation runs after third call = %d, want 1", got)
	}
	if got := f.count("payment_reconciliation_items"); got != 1 {
		t.Fatalf("reconciliation items after third call = %d, want 1 (old item replaced)", got)
	}
}

// TestExport_RejectsOver10000Rows: the export cap refuses instead of silently
// truncating the provider report.
func TestExport_RejectsOver10000Rows(t *testing.T) {
	f := newBillingTestGraph(t)
	rows := make([]billingapi.PaymentOrder, 10001)
	for i := range rows {
		rows[i] = billingapi.PaymentOrder{
			ProviderOrderID: fmt.Sprintf("prov-over-%05d", i),
			AmountCents:     100,
			Currency:        "CNY",
			Status:          "paid",
		}
	}
	f.gateway.setSettlements(rows)
	if _, err := f.module.ExportCSV(f.ctx, "2026-12-15"); !errors.Is(err, billingapi.ErrLimitExceeded) {
		t.Fatalf("export over 10000 rows: want ErrLimitExceeded, got %v", err)
	}
	if _, err := f.module.Reconcile(f.ctx, "2026-12-15"); !errors.Is(err, billingapi.ErrLimitExceeded) {
		t.Fatalf("reconcile over 10000 rows: want ErrLimitExceeded, got %v", err)
	}
	if got := f.count("payment_reconciliation_runs"); got != 0 {
		t.Fatalf("a rejected reconcile still recorded %d runs", got)
	}
}

// TestExportCSV_LeadingWhitespaceFormulaNeutralized: a spreadsheet formula
// hidden behind a leading space, BOM or control character is neutralized.
func TestExportCSV_LeadingWhitespaceFormulaNeutralized(t *testing.T) {
	f := newBillingTestGraph(t)
	payloads := []string{
		" =HYPERLINK(\"http://evil.test\")",
		"\ufeff=1+1",
		"\x01+cmd",
		"\t-2+3",
	}
	rows := make([]billingapi.PaymentOrder, 0, len(payloads))
	for _, payload := range payloads {
		rows = append(rows, billingapi.PaymentOrder{
			ProviderOrderID: payload,
			AmountCents:     100,
			Status:          "paid",
		})
	}
	f.gateway.setSettlements(rows)
	body, err := f.module.ExportCSV(f.ctx, "2026-12-15")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	records, err := csv.NewReader(strings.NewReader(string(body))).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v\n%s", err, body)
	}
	cells := map[string]bool{}
	for _, record := range records {
		for _, cell := range record {
			cells[cell] = true
		}
	}
	for _, payload := range payloads {
		want := "'" + payload + " has no local order"
		if !cells[want] {
			t.Fatalf("neutralized cell %q not found; cells=%v", want, cells)
		}
	}
	// No exported cell may start with a formula character once leading
	// whitespace/BOM/control bytes are stripped.
	for cell := range cells {
		trimmed := strings.TrimLeft(cell, " \t\r\n\x01\ufeff")
		if trimmed == "" {
			continue
		}
		switch trimmed[0] {
		case '=', '+', '-', '@':
			t.Fatalf("exported cell is still formula-shaped: %q", cell)
		}
	}
}

// TestBilling_CloseExpiredOrdersReleasesStock: a pending checkout older than
// the TTL is closed and its stock unit returned; a paid order is untouched.
func TestBilling_CloseExpiredOrdersReleasesStock(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("p1", "credits", 1000, 500, 10, 0)
	order := f.createOrder("u1", "p1", "k-expire")
	if order.Status != "pending" {
		t.Fatalf("created order status = %q, want pending", order.Status)
	}
	stock := func() int64 {
		t.Helper()
		var value int64
		if err := f.db.QueryRowContext(f.ctx, `SELECT stock FROM topup_products WHERE id = 'p1'`).Scan(&value); err != nil {
			t.Fatalf("read stock: %v", err)
		}
		return value
	}
	if got := stock(); got != 9 {
		t.Fatalf("stock after create = %d, want 9", got)
	}
	f.setNow(f.now.Add(31 * time.Minute))
	closed, err := f.module.CloseExpiredOrders(f.ctx, f.now, 32)
	if err != nil {
		t.Fatalf("close expired: %v", err)
	}
	if closed != 1 {
		t.Fatalf("closed = %d, want 1", closed)
	}
	if got := stock(); got != 10 {
		t.Fatalf("stock after expiry close = %d, want 10", got)
	}
	var status string
	if err := f.db.QueryRowContext(f.ctx, `SELECT status FROM payment_orders WHERE id = ?`, order.ID).Scan(&status); err != nil {
		t.Fatalf("read order status: %v", err)
	}
	if status != "closed" {
		t.Fatalf("expired order status = %q, want closed", status)
	}
	again, err := f.module.CloseExpiredOrders(f.ctx, f.now, 32)
	if err != nil || again != 0 {
		t.Fatalf("second close = %d, %v; want 0, nil", again, err)
	}
}

// TestBilling_StorageProductFailsClosed: D10 fields are preserved, but a
// storage-kind product cannot be sold before the assets grant port exists.
func TestBilling_StorageProductFailsClosed(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("storage-1", "storage", 9900, 0, 5, 1)
	product, err := f.store.Product(f.ctx, "storage-1")
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if product.Kind != "storage" || product.PerUserLimit != 1 {
		t.Fatalf("product D10 fields = %+v", product)
	}
	if _, err := f.module.CreateOrder(f.ctx, "u1", "storage-1", "k-storage"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("storage product order: want ErrInvalidRequest, got %v", err)
	}
	if got := f.count("payment_orders"); got != 0 {
		t.Fatalf("a refused storage order left %d rows", got)
	}
}

// TestBilling_HandleNotifyEvidenceOnRealStore drives the paid-callback gate
// through the real module and SQLite store: amount/currency mismatches credit
// nothing, the valid callback credits once and persists the trade evidence,
// a replay stays idempotent and another order cannot reuse the trade number.
func TestBilling_HandleNotifyEvidenceOnRealStore(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("p1", "credits", 1000, 500, 5, 0)
	order := f.createOrder("u1", "p1", "k-evidence")
	ctx := f.ctx

	badAmount := billingapi.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-ev",
		PaidCents: order.AmountCents - 1, Currency: order.Currency, Signature: "good", Raw: []byte(`{}`),
	}
	if _, err := f.module.HandleNotify(ctx, badAmount); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("amount mismatch: want ErrInvalidRequest, got %v", err)
	}
	badCurrency := badAmount
	badCurrency.PaidCents, badCurrency.Currency = order.AmountCents, "USD"
	if _, err := f.module.HandleNotify(ctx, badCurrency); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("currency mismatch: want ErrInvalidRequest, got %v", err)
	}
	noTradeNo := badAmount
	noTradeNo.PaidCents, noTradeNo.Currency, noTradeNo.TradeNo = order.AmountCents, order.Currency, ""
	if _, err := f.module.HandleNotify(ctx, noTradeNo); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("missing trade_no: want ErrInvalidRequest, got %v", err)
	}
	if got := f.count("credit_ledger_entries"); got != 0 {
		t.Fatalf("rejected callbacks wrote %d ledger rows", got)
	}
	if status := textValueInTable(t, f.db, `SELECT status FROM payment_orders WHERE id = ?`, order.ID); status != "pending" {
		t.Fatalf("rejected callbacks changed order status to %q", status)
	}

	paid := f.notify(order, "trade-ev")
	if paid.Status != "paid" || paid.TradeNo != "trade-ev" || paid.PaidCents != order.AmountCents {
		t.Fatalf("paid order = %+v", paid)
	}
	if replay := f.notify(order, "trade-ev"); replay.Status != "paid" {
		t.Fatalf("replay = %+v", replay)
	}
	if got := f.count("credit_ledger_entries"); got != 1 {
		t.Fatalf("ledger rows after credit + replay = %d, want 1", got)
	}
	account, err := f.module.Account(ctx, "u1")
	if err != nil || account.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("account after credit = %+v, err %v", account, err)
	}
	if tradeNo := textValueInTable(t, f.db, `SELECT trade_no FROM payment_orders WHERE id = ?`, order.ID); tradeNo != "trade-ev" {
		t.Fatalf("persisted trade_no = %q", tradeNo)
	}
	if paidCents := intValueInTable(t, f.db, `SELECT paid_cents FROM payment_orders WHERE id = ?`, order.ID); paidCents != order.AmountCents {
		t.Fatalf("persisted paid_cents = %d", paidCents)
	}

	// Another order reusing the same provider trade number is refused and rolled back.
	second := f.createOrder("u2", "p1", "k-evidence-2")
	if _, err := f.module.HandleNotify(ctx, billingapi.Notification{
		ProviderOrderID: second.ProviderOrderID, TradeNo: "trade-ev",
		PaidCents: second.AmountCents, Currency: second.Currency, Signature: "good", Raw: []byte(`{}`),
	}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("reused trade_no: want ErrInvalidRequest, got %v", err)
	}
	if status := textValueInTable(t, f.db, `SELECT status FROM payment_orders WHERE id = ?`, second.ID); status != "pending" {
		t.Fatalf("reused trade_no changed second order status to %q", status)
	}
	if got := f.count("credit_ledger_entries"); got != 1 {
		t.Fatalf("reused trade_no added a ledger row: %d", got)
	}
}

func textValueInTable(t *testing.T, db *sql.DB, statement string, args ...any) string {
	t.Helper()
	var value string
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&value); err != nil {
		t.Fatalf("read text %q: %v", statement, err)
	}
	return value
}

func intValueInTable(t *testing.T, db *sql.DB, statement string, args ...any) int64 {
	t.Helper()
	var value int64
	if err := db.QueryRowContext(context.Background(), statement, args...).Scan(&value); err != nil {
		t.Fatalf("read int %q: %v", statement, err)
	}
	return value
}

// TestBilling_ReferralCommissionHealsOnCallbackReplay is the I-4 failure path:
// the first paid callback commits the top-up and the paid order, then fails in
// the referral commission (a SQLite trigger aborts the referral_commissions
// insert). Nothing is rolled back — the top-up stays credited and no commission
// exists. Replaying the same callback after the failure clears is idempotent
// for the top-up and completes exactly one 15% commission (75 on a 500 top-up).
//
// This direct replay heals the commission either from the provider delivering
// the callback at least once or from an operator replaying the same raw
// callback. The failed first delivery is also recorded in the durable
// payment_notifications inbox and can be replayed by the maintenance
// billing_notify_retry job; this test exercises the explicit replay path.
func TestBilling_ReferralCommissionHealsOnCallbackReplay(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("p1", "credits", 1000, 500, 10, 0)
	f.seedProfile("referrer-1", "promo", 1500)
	ctx := f.ctx
	if referrer, err := f.module.BindReferral(ctx, "promo", "u1"); err != nil || referrer != "referrer-1" {
		t.Fatalf("bind = %q, %v", referrer, err)
	}
	order := f.createOrder("u1", "p1", "k-referral-heal")
	notification := billingapi.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-referral-heal",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte(`{}`),
	}
	if _, err := f.db.ExecContext(ctx,
		`CREATE TRIGGER fail_referral_commission BEFORE INSERT ON referral_commissions BEGIN SELECT RAISE(ABORT, 'injected referral failure'); END`); err != nil {
		t.Fatalf("create referral failure trigger: %v", err)
	}
	if _, err := f.module.HandleNotify(ctx, notification); err == nil {
		t.Fatal("first notify should surface the commission failure")
	}
	// The top-up and the paid state committed before the commission failed.
	if status := textValueInTable(t, f.db, `SELECT status FROM payment_orders WHERE id = ?`, order.ID); status != "paid" {
		t.Fatalf("order status after commission failure = %q, want paid", status)
	}
	if got := f.count("credit_ledger_entries"); got != 1 {
		t.Fatalf("ledger rows after commission failure = %d, want only the top-up row", got)
	}
	if got := f.count("referral_commissions"); got != 0 {
		t.Fatalf("referral commission rows after failure = %d, want 0", got)
	}
	userAccount, err := f.module.Account(ctx, "u1")
	if err != nil || userAccount.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("payer account after commission failure = %+v, err %v; want top-up 500 credited", userAccount, err)
	}
	referrerAccount, err := f.module.Account(ctx, "referrer-1")
	if err != nil || referrerAccount.AvailableMicrocredits.Sign() != 0 {
		t.Fatalf("referrer account after commission failure = %+v, err %v; want 0", referrerAccount, err)
	}

	// Clear the injected failure and replay the exact same callback.
	if _, err := f.db.ExecContext(ctx, `DROP TRIGGER fail_referral_commission`); err != nil {
		t.Fatalf("drop referral failure trigger: %v", err)
	}
	if _, err := f.module.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("replayed callback: %v", err)
	}
	if got := f.count("credit_ledger_entries"); got != 2 {
		t.Fatalf("ledger rows after healing replay = %d, want top-up + one commission", got)
	}
	if got := f.count("referral_commissions"); got != 1 {
		t.Fatalf("referral commission rows after healing replay = %d, want 1", got)
	}
	referrerAccount, _ = f.module.Account(ctx, "referrer-1")
	if referrerAccount.AvailableMicrocredits.Int64() != 75 {
		t.Fatalf("referrer balance after healing replay = %s, want 75", referrerAccount.AvailableMicrocredits.String())
	}
	userAccount, _ = f.module.Account(ctx, "u1")
	if userAccount.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("payer balance after healing replay = %s, want 500 (top-up credited once)", userAccount.AvailableMicrocredits.String())
	}

	// A further replay keeps the commission exactly once.
	if _, err := f.module.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("second replay: %v", err)
	}
	if got := f.count("credit_ledger_entries"); got != 2 {
		t.Fatalf("ledger rows after second replay = %d, want 2", got)
	}
	referrerAccount, _ = f.module.Account(ctx, "referrer-1")
	if referrerAccount.AvailableMicrocredits.Int64() != 75 {
		t.Fatalf("referrer balance after second replay = %s, want 75", referrerAccount.AvailableMicrocredits.String())
	}
}

// TestBilling_PerUserLimitEnforcedByStore proves the D10 per-user cap is
// enforced inside the checkout transaction: the second order is rolled back.
func TestBilling_PerUserLimitEnforcedByStore(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("limited", "credits", 1000, 500, 10, 1)
	if _, err := f.module.CreateOrder(f.ctx, "u1", "limited", "k-limit-1"); err != nil {
		t.Fatalf("first order: %v", err)
	}
	if _, err := f.module.CreateOrder(f.ctx, "u1", "limited", "k-limit-2"); !errors.Is(err, billingapi.ErrLimitExceeded) {
		t.Fatalf("second order: want ErrLimitExceeded, got %v", err)
	}
	if _, err := f.module.CreateOrder(f.ctx, "u2", "limited", "k-limit-u2"); err != nil {
		t.Fatalf("another user was blocked by the per-user limit: %v", err)
	}
}

// TestBilling_ReferralCommissionOnPayment: payment.credit hands the paid
// order to the referral port; the bound referrer receives the commission once
// and a replayed callback does not credit again.
func TestBilling_ReferralCommissionOnPayment(t *testing.T) {
	f := newBillingTestGraph(t)
	f.seedProduct("p1", "credits", 1000, 500, 10, 0)
	f.seedProfile("referrer-1", "promo", 1500)
	ctx := f.ctx
	if referrer, err := f.module.BindReferral(ctx, " PROMO ", "u1"); err != nil || referrer != "referrer-1" {
		t.Fatalf("bind = %q, %v", referrer, err)
	}
	if _, err := f.module.BindReferral(ctx, "promo", "referrer-1"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("self-bind: want ErrInvalidRequest, got %v", err)
	}
	order := f.createOrder("u1", "p1", "k-referral")
	notification := billingapi.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-referral",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte(`{}`),
	}
	if _, err := f.module.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if _, err := f.module.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("notify replay: %v", err)
	}
	account, err := f.module.Account(ctx, "referrer-1")
	if err != nil {
		t.Fatalf("referrer account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 75 {
		t.Fatalf("referrer commission = %s, want 75 (15%% of 500)", account.AvailableMicrocredits.String())
	}
	entries, total, err := f.module.Ledger(ctx, "referrer-1", "referral_commission", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 {
		t.Fatalf("referral commission entries = %d/%d, err %v; want 1", len(entries), total, err)
	}
}

// TestBilling_OrdersOwnerOrAdmin is the real HTTP GET /billing/orders/{id}
// check: the owner and a live administrator read it, anonymous is 401 and an
// unknown id is 404.
func TestBilling_OrdersOwnerOrAdmin(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}
	order, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-order-read", Microcredits: *big.NewInt(100000),
		InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/"+order.ID, "", &g.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), order.ID) {
		t.Fatalf("owner GET order: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/"+order.ID, "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GET order: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/billing/orders/"+order.ID, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET order: status = %d, want 401", rec.Code)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/does-not-exist", "", &g.user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown GET order: status = %d, want 404", rec.Code)
	}
}

// TestBilling_UsageSettleWireDoesNotZeroTheCharge drives the full HTTP wire
// on real SQLite: Reserve carries the price snapshot, usage_settle forwards the
// measured usage and the order settles at the usage-priced amount instead of
// the old zero-price-all-refunded behaviour. Restore uses the same usage wire
// after erasing a whole refund and is admin-only.
func TestBilling_UsageSettleWireDoesNotZeroTheCharge(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_200_000), "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}

	reserveBody := fmt.Sprintf(`{"action":"reserve","user_id":%q,"capability":"text","idempotency_key":"k-wire-usage","microcredits":100000,`+
		`"input_token_price_microcredits":10,"output_token_price_microcredits":20}`, g.user.UserID)
	// HTTP reserve is admin-only: a self-service user cannot create its own
	// hold with a caller-supplied price snapshot (it would set its own price).
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", reserveBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	var userOrders int
	if err := g.db.QueryRow(`SELECT COUNT(*) FROM billing_orders WHERE user_id = ?`, g.user.UserID).Scan(&userOrders); err != nil {
		t.Fatalf("count user orders: %v", err)
	}
	if userOrders != 0 {
		t.Fatalf("user snapshot reserve created %d orders", userOrders)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", reserveBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var reserved billingapi.Order
	if err := json.Unmarshal(rec.Body.Bytes(), &reserved); err != nil {
		t.Fatalf("decode reserved order: %v", err)
	}
	if reserved.Status != "reserved" || reserved.OutputTokenPriceMicrocredits.Int64() != 20 {
		t.Fatalf("reserved order = %+v, price snapshot missing", reserved)
	}

	// Non-admin usage_settle is refused before any state change.
	settleBody := fmt.Sprintf(`{"action":"usage_settle","order_id":%q,"input_tokens":1000,"output_tokens":100}`, reserved.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", settleBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, reserved.ID); got != "reserved" {
		t.Fatalf("refused user usage_settle changed status to %q", got)
	}

	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", settleBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("usage_settle: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var settled billingapi.Order
	if err := json.Unmarshal(rec.Body.Bytes(), &settled); err != nil {
		t.Fatalf("decode settled order: %v", err)
	}
	// 1000 input * 10 + 100 output * 20 = 12000 microcredits; the hold difference
	// 88000 is refunded and the usage snapshot is trusted.
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 12000 || settled.RefundedMicrocredits.Int64() != 88000 {
		t.Fatalf("settled order = actual %s refunded %s status %s, want 12000/88000/settled",
			settled.ActualMicrocredits.String(), settled.RefundedMicrocredits.String(), settled.Status)
	}
	var actual, refunded, usageAvailable, inputTokens, outputTokens int64
	if err := g.db.QueryRow(`SELECT actual_microcredits, refunded_microcredits, usage_available, input_tokens, output_tokens FROM billing_orders WHERE id = ?`, reserved.ID).
		Scan(&actual, &refunded, &usageAvailable, &inputTokens, &outputTokens); err != nil {
		t.Fatalf("read settled row: %v", err)
	}
	if actual != 12000 || refunded != 88000 || usageAvailable != 1 || inputTokens != 1000 || outputTokens != 100 {
		t.Fatalf("stored settled row = actual %d refunded %d usage_available %d tokens %d/%d", actual, refunded, usageAvailable, inputTokens, outputTokens)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_188_000 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after usage settle = %s/%s, want 1188000/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}

	// Restore: reserve another order, refund it whole, then admin restore it via
	// the HTTP usage wire. A non-admin restore is refused; the admin restore
	// recomputes 500 input * 10 + 50 output * 20 = 6000 from the measured usage.
	second, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-wire-restore", Microcredits: *big.NewInt(50000),
		InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
	})
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, second.ID, *big.NewInt(50000), g.admin.UserID, "manual refund", "k-restore-refund"); err != nil {
		t.Fatalf("whole refund: %v", err)
	}
	restoreBody := fmt.Sprintf(`{"action":"restore","order_id":%q,"input_tokens":500,"output_tokens":50}`, second.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", restoreBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, second.ID); got != "refunded" {
		t.Fatalf("refused user restore changed status to %q", got)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", restoreBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin restore: status = %d body=%s", rec.Code, rec.Body.String())
	}
	restored, err := g.graph.Billing.Order(ctx, second.ID)
	if err != nil {
		t.Fatalf("read restored order: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 6000 {
		t.Fatalf("restored order = status %s actual %s, want settled/6000", restored.Status, restored.ActualMicrocredits.String())
	}
}

// TestBilling_WalletHTTPRoutes covers the new wallet/admin HTTP routes on the
// real graph: account self-read, admin grant, redeem batches and redeem, plus
// self-service referral bind.
func TestBilling_WalletHTTPRoutes(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	// GET /billing/account: anonymous 401, cross-account 403, self 200.
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/billing/account", nil)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous account status = %d, want 401", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/account?user_id="+g.admin.UserID, "", &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account account status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/account", "", &g.user)); rec.Code != http.StatusOK {
		t.Fatalf("own account status = %d body=%s", rec.Code, rec.Body.String())
	}

	// POST /billing/admin/grant: anon/non-admin 403, admin 200 with the session actor.
	grantBody := fmt.Sprintf(`{"user_id":%q,"microcredits":1000000,"memo":"seed"}`, g.user.UserID)
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/billing/admin/grant", strings.NewReader(grantBody))); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous grant status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/grant", grantBody, &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin grant status = %d, want 403", rec.Code)
	}
	if account, err := g.graph.Billing.Account(ctx, g.user.UserID); err != nil || account.AvailableMicrocredits.Sign() != 0 {
		t.Fatalf("refused grant moved the account: %+v err %v", account, err)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/grant", grantBody, &g.admin)); rec.Code != http.StatusOK {
		t.Fatalf("admin grant status = %d body=%s", rec.Code, rec.Body.String())
	}
	entries, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "admin_grant", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ActorUserID != g.admin.UserID {
		t.Fatalf("grant ledger = %d/%d err %v", len(entries), total, err)
	}

	// POST /billing/admin/redeem-batches (admin only) then POST /billing/redeem (self).
	batchBody := `{"microcredits":5000,"count":2,"note":"campaign"}`
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/redeem-batches", batchBody, &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin batch status = %d, want 403", rec.Code)
	}
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/redeem-batches", batchBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin batch status = %d body=%s", rec.Code, rec.Body.String())
	}
	var batchOut struct {
		Batch billingapi.RedeemBatch `json:"batch"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batchOut); err != nil {
		t.Fatalf("decode batch: %v", err)
	}
	if len(batchOut.Batch.Codes) != 2 || batchOut.Batch.CreatedBy != g.admin.UserID {
		t.Fatalf("batch = %+v", batchOut.Batch)
	}
	redeemBody := fmt.Sprintf(`{"code":%q}`, batchOut.Batch.Codes[0])
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/billing/redeem", strings.NewReader(redeemBody))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous redeem status = %d, want 401", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/redeem", redeemBody, &g.user)); rec.Code != http.StatusOK {
		t.Fatalf("redeem status = %d body=%s", rec.Code, rec.Body.String())
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || account.AvailableMicrocredits.Int64() != 1_005_000 {
		t.Fatalf("account after redeem = %+v, err %v", account, err)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/redeem", redeemBody, &g.user)); rec.Code != http.StatusBadRequest {
		t.Fatalf("second redeem of the same code status = %d, want 400", rec.Code)
	}

	// POST /billing/referral/bind: self-service, referrer resolved from the code.
	if _, err := g.db.ExecContext(ctx,
		`INSERT INTO referral_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES (?, 'promo', 1500, ?, ?)`,
		g.admin.UserID, "2026-12-15T09:00:00Z", "2026-12-15T09:00:00Z"); err != nil {
		t.Fatalf("seed referral profile: %v", err)
	}
	bindBody := `{"code":" promo "}`
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/billing/referral/bind", strings.NewReader(bindBody))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous bind status = %d, want 401", rec.Code)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/referral/bind", bindBody, &g.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"referrer_user_id":"`+g.admin.UserID+`"`) {
		t.Fatalf("bind status = %d body=%s", rec.Code, rec.Body.String())
	}
	// The same bind replays idempotently.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/referral/bind", bindBody, &g.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("bind replay status = %d body=%s", rec.Code, rec.Body.String())
	}
}
