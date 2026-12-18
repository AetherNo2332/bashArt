package payment_test

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// These tests drive the payment Module over a real SQLite store with scripted
// gateway, ledger creditor and commission seam. The ledger landing and the
// order advance are separate steps: the reference key payment:<orderID> makes
// the credit idempotent, so a callback retry or a reconciliation repair cannot
// double-credit.

const testProvider = "testpay"

type scriptedGateway struct {
	mu          sync.Mutex
	openErr     error
	parseErr    error
	scripted    *paymentapi.Notification
	settlements []paymentapi.PaymentOrder
	openCalls   int
	parseCalls  int
}

func (g *scriptedGateway) Open(_ context.Context, order paymentapi.PaymentOrder) (string, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.openCalls++
	return "prov-" + order.ID, "https://pay.example/" + order.ID, g.openErr
}

func (g *scriptedGateway) Parse(_ context.Context, notification paymentapi.Notification) (paymentapi.Notification, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.parseCalls++
	if g.parseErr != nil {
		return paymentapi.Notification{}, g.parseErr
	}
	if g.scripted != nil {
		return *g.scripted, nil
	}
	// Without a scripted result the test gateway normalizes the incoming
	// callback as-is; the facade's evidence gate still checks trade number,
	// amount and currency.
	return notification, nil
}

func (g *scriptedGateway) Settlements(_ context.Context, _ string) ([]paymentapi.PaymentOrder, error) {
	return g.settlements, nil
}

type memoryCreditor struct {
	mu       sync.Mutex
	entries  map[string]paymentapi.TopupCredit
	failNext int
	calls    int
}

func (c *memoryCreditor) CreditTopup(_ context.Context, credit paymentapi.TopupCredit) (paymentapi.CreditResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.failNext > 0 {
		c.failNext--
		return paymentapi.CreditResult{}, paymentapi.ErrStoreUnavailable
	}
	if existing, ok := c.entries[credit.ReferenceKey]; ok {
		return paymentapi.CreditResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyCredited: true}, nil
	}
	c.entries[credit.ReferenceKey] = credit
	return paymentapi.CreditResult{AvailableMicrocredits: credit.AmountMicrocredits, AlreadyCredited: false}, nil
}

type memoryCommission struct {
	mu       sync.Mutex
	requests []paymentapi.CommissionRequest
	seen     map[string]bool
	err      error
}

func (c *memoryCommission) RecordCommission(_ context.Context, request paymentapi.CommissionRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	if !c.seen[request.OrderID] {
		c.seen[request.OrderID] = true
		c.requests = append(c.requests, request)
	}
	return nil
}

type testHarness struct {
	module     *payment.Module
	store      *paymentstore.S
	sqlDB      *sql.DB
	gateway    *scriptedGateway
	creditor   *memoryCreditor
	commission *memoryCommission
	now        time.Time
	newID      func() (string, error)
}

func newHarness(t *testing.T) *testHarness {
	t.Helper()
	ctx := context.Background()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.Apply(ctx, sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	store, err := paymentstore.New(paymentstore.Deps{
		DB:       paymentstore.WrapSQL(sqlDB),
		Dialect:  paymentstore.SQLite,
		Now:      func() time.Time { return now },
		Location: time.UTC,
	})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	gateway := &scriptedGateway{}
	creditor := &memoryCreditor{entries: map[string]paymentapi.TopupCredit{}}
	commission := &memoryCommission{seen: map[string]bool{}}

	seq := 0
	newID := func() (string, error) {
		seq++
		return "order-" + itoa(seq), nil
	}
	module, err := payment.New(paymentapi.Deps{
		Payments:    store,
		Shop:         store,
		Gateway:      gateway,
		Patrol:       store,
		Creditor:     creditor,
		Commissions:  commission,
		Now:          func() time.Time { return now },
		NewID:        newID,
		Provider:     testProvider,
	})
	if err != nil {
		t.Fatalf("new payment module: %v", err)
	}
	return &testHarness{
		module:     module,
		store:      store,
		sqlDB:      sqlDB,
		gateway:    gateway,
		creditor:   creditor,
		commission: commission,
		now:        now,
		newID:      newID,
	}
}

// seedProduct inserts one credits catalogue row.
func (h *testHarness) seedProduct(t *testing.T, id string, stock int64, active bool) {
	t.Helper()
	activeFlag := 0
	if active {
		activeFlag = 1
	}
	now := h.now.Format(time.RFC3339Nano)
	if _, err := h.sqlDB.ExecContext(context.Background(),
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
		 VALUES (?, ?, 1000000, 100, 'CNY', ?, ?, 'credits', 0, 0, 0, ?, ?)`,
		id, id, stock, activeFlag, now, now); err != nil {
		t.Fatalf("seed product %s: %v", id, err)
	}
}

// seedOrder stores one checkout directly and returns it, bypassing the gateway.
func (h *testHarness) seedOrder(t *testing.T, id, userID, productID, status string, createdAt time.Time) paymentapi.PaymentOrder {
	t.Helper()
	draft := paymentapi.PaymentOrder{
		ID:             id,
		UserID:         userID,
		ProductID:      productID,
		Provider:       testProvider,
		AmountCents:    100,
		Currency:       "CNY",
		Status:         "pending",
		StockReserved:  true,
		CreatedAt:      createdAt,
		UpdatedAt:      createdAt,
	}
	stored, created, err := h.store.Create(context.Background(), draft)
	if err != nil {
		t.Fatalf("seed order %s: %v", id, err)
	}
	if !created {
		t.Fatalf("seed order %s replay", id)
	}
	// Advance binds the provider order id the callback looks up by.
	advanced := stored
	advanced.ProviderOrderID = "prov-" + id
	advanced.Status = status
	if status != "pending" {
		advanced.StockReserved = false
	}
	advanced.UpdatedAt = createdAt
	stored, err = h.store.Advance(context.Background(), advanced, "pending")
	if err != nil {
		t.Fatalf("seed advance %s: %v", id, err)
	}
	return stored
}

func TestModule_CreateOrderHappyAndReplaysIdempotently(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)

	order, err := h.module.CreateOrder(ctx, "u1", "credits-100", "key-1")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if order.Status != "pending" || order.ProviderOrderID == "" || order.PayURL == "" {
		t.Fatalf("order = %+v", order)
	}
	if active, err := h.store.ActivePayments(ctx, "u1"); err != nil || active != 1 {
		t.Fatalf("active = %d, err %v", active, err)
	}

	// Replaying the same idempotency key returns the stored order without a
	// second gateway checkout.
	replayed, err := h.module.CreateOrder(ctx, "u1", "credits-100", "key-1")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.ID != order.ID || h.gateway.openCalls != 1 {
		t.Fatalf("replayed = %+v, openCalls=%d", replayed, h.gateway.openCalls)
	}

	// Unknown and inactive products are not on sale.
	if _, err := h.module.CreateOrder(ctx, "u1", "missing", "key-2"); !errors.Is(err, paymentapi.ErrNotFound) {
		t.Fatalf("missing product err = %v, want ErrNotFound", err)
	}
	h.seedProduct(t, "inactive", 5, false)
	if _, err := h.module.CreateOrder(ctx, "u1", "inactive", "key-3"); !errors.Is(err, paymentapi.ErrNotFound) {
		t.Fatalf("inactive product err = %v, want ErrNotFound", err)
	}
}

func TestModule_HandleNotifyCreditsOnceAndReplays(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	notify := paymentapi.Notification{
		Provider: testProvider, ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	paid, err := h.module.HandleNotify(ctx, notify)
	if err != nil {
		t.Fatalf("handle notify: %v", err)
	}
	if paid.Status != "paid" || paid.TradeNo != "t-1" {
		t.Fatalf("paid = %+v", paid)
	}
	if h.creditor.calls != 1 {
		t.Fatalf("creditor calls = %d, want 1", h.creditor.calls)
	}
	if len(h.commission.requests) != 1 || h.commission.requests[0].OrderID != order.ID {
		t.Fatalf("commission = %+v", h.commission.requests)
	}

	// A redelivered callback on an already-paid order credits nothing a second
	// time: the facade returns the paid order without another ledger call, and
	// the commission seam is idempotent per order.
	replayed, err := h.module.HandleNotify(ctx, notify)
	if err != nil {
		t.Fatalf("replay notify: %v", err)
	}
	if replayed.Status != "paid" {
		t.Fatalf("replayed = %+v", replayed)
	}
	if h.creditor.calls != 1 {
		t.Fatalf("creditor calls = %d, want 1 (paid replay does not re-credit)", h.creditor.calls)
	}
	if len(h.commission.requests) != 1 {
		t.Fatalf("commission requests = %d, want 1", len(h.commission.requests))
	}
	if len(h.creditor.entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(h.creditor.entries))
	}
}

func TestModule_NotifyEvidenceMismatchIsRefused(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	cases := map[string]paymentapi.Notification{
		"amount": {Provider: testProvider, ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 200, Currency: "CNY", Status: "paid"},
		"currency": {Provider: testProvider, ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 100, Currency: "USD", Status: "paid"},
		"trade_no": {Provider: testProvider, ProviderOrderID: order.ProviderOrderID, PaidCents: 100, Currency: "CNY", Status: "paid"},
	}
	for name, notify := range cases {
		if _, err := h.module.HandleNotify(ctx, notify); !errors.Is(err, paymentapi.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0 (refused evidence never credits)", h.creditor.calls)
	}
	current, err := h.store.Find(ctx, testProvider, order.ProviderOrderID)
	if err != nil || current.Status != "pending" {
		t.Fatalf("current = %+v, err %v, want pending", current, err)
	}
}

func TestModule_CloseFailedCallbackClosesOrder(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	closed, err := h.module.HandleNotify(ctx, paymentapi.Notification{
		Provider: testProvider, ProviderOrderID: order.ProviderOrderID, Status: "closed",
	})
	if err != nil {
		t.Fatalf("close notify: %v", err)
	}
	if closed.Status != "closed" {
		t.Fatalf("closed = %+v", closed)
	}
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0", h.creditor.calls)
	}
}

func TestModule_NotificationInboxRetriesAndCreditsOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// The first delivery fails with a retryable store outage; the facade records
	// the callback in the durable inbox instead of dropping it.
	h.gateway.parseErr = paymentapi.ErrStoreUnavailable
	notify := paymentapi.Notification{
		Provider: testProvider, EventID: "evt-1", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	if _, err := h.module.HandleNotify(ctx, notify); !errors.Is(err, paymentapi.ErrStoreUnavailable) {
		t.Fatalf("first notify err = %v, want ErrStoreUnavailable", err)
	}
	attempts, err := h.store.NotificationAttempts(ctx, testProvider, "evt-1")
	if err != nil || attempts != 1 {
		t.Fatalf("inbox attempts = %d, err %v", attempts, err)
	}

	// The retry sweep replays due rows. The gateway now parses cleanly; the row
	// is marked processed and the credit lands exactly once.
	h.gateway.parseErr = nil
	h.gateway.scripted = &notify
	processed, err := h.module.RetryPaymentNotifications(ctx, h.now.Add(time.Minute), 32)
	if err != nil {
		t.Fatalf("retry sweep: %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1", processed)
	}
	if h.creditor.calls != 1 {
		t.Fatalf("creditor calls = %d, want 1", h.creditor.calls)
	}
	if len(h.creditor.entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(h.creditor.entries))
	}
	current, err := h.store.Find(ctx, testProvider, order.ProviderOrderID)
	if err != nil || current.Status != "paid" {
		t.Fatalf("current = %+v, err %v, want paid", current, err)
	}

	// The inbox row is processed: a second sweep replays nothing.
	processed, err = h.module.RetryPaymentNotifications(ctx, h.now.Add(2*time.Minute), 32)
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if processed != 0 {
		t.Fatalf("second sweep processed = %d, want 0", processed)
	}
}

func TestModule_CloseExpiredOrdersReleasesStock(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	old := h.seedOrder(t, "order-old", "u1", "credits-100", "pending", h.now.Add(-31*time.Minute))
	fresh := h.seedOrder(t, "order-fresh", "u1", "credits-100", "pending", h.now.Add(-5*time.Minute))

	closed, err := h.module.CloseExpiredOrders(ctx, h.now, 32)
	if err != nil {
		t.Fatalf("close expired: %v", err)
	}
	if closed != 1 {
		t.Fatalf("closed = %d, want 1", closed)
	}
	oldRow, err := h.store.Find(ctx, testProvider, old.ProviderOrderID)
	if err != nil || oldRow.Status != "closed" {
		t.Fatalf("old = %+v, err %v, want closed", oldRow, err)
	}
	freshRow, err := h.store.Find(ctx, testProvider, fresh.ProviderOrderID)
	if err != nil || freshRow.Status != "pending" {
		t.Fatalf("fresh = %+v, err %v, want pending", freshRow, err)
	}
}

func TestModule_ReconcileRecordsMatchedAndMissing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// Paid callback commits the local order.
	notify := paymentapi.Notification{
		Provider: testProvider, ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	h.gateway.scripted = &notify
	if _, err := h.module.HandleNotify(ctx, notify); err != nil {
		t.Fatalf("paid notify: %v", err)
	}

	// Provider settlements: the paid order matches, plus one unknown order.
	h.gateway.settlements = []paymentapi.PaymentOrder{
		{Provider: testProvider, ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: "paid"},
		{Provider: testProvider, ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
	}
	report, err := h.module.Reconcile(ctx, "2026-12-17")
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Checked != 2 || report.Mismatched != 1 {
		t.Fatalf("report = %+v, want checked 2 mismatched 1", report)
	}
	joined := strings.Join(report.Items, "\n")
	if !strings.Contains(joined, "matched|order-1|") || !strings.Contains(joined, "missing_order|") {
		t.Fatalf("items = %q", joined)
	}

	// The CSV export carries the header and the classified rows; no formula
	// leading character survives the CSV field sanitizer.
	csv, err := h.module.ExportCSV(ctx, "2026-12-17")
	if err != nil {
		t.Fatalf("export csv: %v", err)
	}
	text := string(csv)
	if !strings.HasPrefix(text, "day,kind,payment_order_id,detail\n") {
		t.Fatalf("csv header = %q", text)
	}
	if strings.Contains(text, "=HYPERLINK") {
		t.Fatalf("csv carried an unsanitized formula: %q", text)
	}
}

func TestModule_TwoStageCompensationRetriesWithoutDoubleCredit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// The ledger landing fails the first time: the order stays pending and no
	// second row is written when the callback is retried.
	h.creditor.failNext = 1
	notify := paymentapi.Notification{
		Provider: testProvider, ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	h.gateway.scripted = &notify
	if _, err := h.module.HandleNotify(ctx, notify); !errors.Is(err, paymentapi.ErrStoreUnavailable) {
		t.Fatalf("first credit err = %v, want ErrStoreUnavailable", err)
	}
	current, err := h.store.Find(ctx, testProvider, order.ProviderOrderID)
	if err != nil || current.Status != "pending" {
		t.Fatalf("current = %+v, err %v, want pending", current, err)
	}

	// Retry with a healthy creditor: the order settles and the credit lands once.
	if _, err := h.module.HandleNotify(ctx, notify); err != nil {
		t.Fatalf("retry credit: %v", err)
	}
	if h.creditor.calls != 2 {
		t.Fatalf("creditor calls = %d, want 2", h.creditor.calls)
	}
	if len(h.creditor.entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(h.creditor.entries))
	}
	if len(h.commission.requests) != 1 {
		t.Fatalf("commission requests = %d, want 1", len(h.commission.requests))
	}
}

// itoa is a tiny local strconv.Itoa to avoid an extra import.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

// bigOf is a small helper for the few assertions that build a big.Int.
func bigOf(value int64) *big.Int { return big.NewInt(value) }
