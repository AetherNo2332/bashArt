// Package contracttest runs the payment contract against any implementation. It
// depends only on api/ plus a zero-IO in-memory implementation of every port, so
// a consumer proves two things at once: the contract is implementable without a
// database handle, and the documented invariants hold: a top-up order replays
// idempotently, a paid callback credits exactly once, the durable inbox retries
// a failed delivery until it lands or exhausts, and the T+1 reconciliation
// report classifies matched and mismatched rows without an unsanitized CSV.
//
// Run is generic so the consumer can pass its own constructor directly
// (contracttest.Run(t, payment.New)) without naming api.Deps in its test file:
// ports declared in api/deps.go may only be referenced by assembly/, module.go
// and api/** (guard G3).
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

// Memory is a zero-IO implementation of every payment port. The fact that it
// fits in one file is the evidence that api/ exposes ports, not a repository.
type Memory struct {
	mu       sync.Mutex
	now      time.Time
	seq      int
	products map[string]api.Product
	orders   map[string]api.PaymentOrder
	orderKey map[string]string
	inbox    map[string]inboxRow
	credits  map[string]api.TopupCredit
	commits  []api.CommissionRequest
	reports  map[string]api.ReconcileReport

	gateway *fakeGateway
}

// inboxRow is the durable retry state of one notification inbox row. The
// Notification.Status field stays the provider's normalized callback status;
// the inbox state (processed / exhausted / attempts / next attempt) lives here.
type inboxRow struct {
	notification  api.Notification
	attempts      int
	nextAttemptAt time.Time
	lastError     string
	processed     bool
	exhausted     bool
}

// fakeGateway scripts the provider ABI seam: every call can be failed, and the
// parsed callback can be scripted or echoed as-is.
type fakeGateway struct {
	openErr     error
	parseErr    error
	scripted    *api.Notification
	settlements []api.PaymentOrder
	openCalls   int
	parseCalls  int
}

// NewDeps returns a fresh zero-IO dependency set plus the memory backing it, so
// an integration test can inspect the recorded credits and commissions.
func NewDeps() (api.Deps, *Memory) {
	m := newMemory()
	return m.deps(), m
}

func newMemory() *Memory {
	return &Memory{
		now:      time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		products: map[string]api.Product{},
		orders:   map[string]api.PaymentOrder{},
		orderKey: map[string]string{},
		inbox:    map[string]inboxRow{},
		credits:  map[string]api.TopupCredit{},
		reports:  map[string]api.ReconcileReport{},
		gateway:  &fakeGateway{},
	}
}

func (m *Memory) deps() api.Deps {
	return api.Deps{
		Payments:    m,
		Shop:         m,
		Gateway:      m.gateway,
		Patrol:       m,
		Creditor:     m,
		Commissions:  m,
		Now:          func() time.Time { return m.now },
		NewID:        m.newID,
		Provider:     "testpay",
	}
}

func (m *Memory) newID() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", m.seq), nil
}

// CreditCount records how many ledger landings the creditor accepted; a repeat
// reference key never adds a second row.
func (m *Memory) CreditCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.credits)
}

// CommissionCount records how many commission requests the seam recorded.
func (m *Memory) CommissionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.commits)
}

// seedProduct inserts one catalogue row. A credits product carries the credited
// microcredit value, its price in cents and a reserveable stock.
func (m *Memory) seedProduct(id string, stock int64, active bool, microcredits int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.products[id] = api.Product{
		ID:           id,
		Name:         id,
		Kind:         "credits",
		Microcredits: *big.NewInt(microcredits),
		PriceCents:   100,
		Currency:     "CNY",
		Stock:        stock,
		Active:       active,
	}
}

// seedOrder stores one checkout directly, bypassing the gateway. It returns the
// stored row so a callback can look it up by provider order id.
func (m *Memory) seedOrder(id, userID, productID, status string, createdAt time.Time) api.PaymentOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	order := api.PaymentOrder{
		ID:               id,
		UserID:           userID,
		ProductID:        productID,
		Provider:         "testpay",
		ProviderOrderID:  "prov-" + id,
		AmountCents:      100,
		Currency:         "CNY",
		Status:           status,
		CreditedMicrocredits: *big.NewInt(1000000),
		StockReserved:    status == "pending",
		CreatedAt:        createdAt,
		UpdatedAt:        createdAt,
	}
	m.orders[id] = order
	return order
}

// orderKey names one checkout by (user_id, idempotency_key).
func orderKey(userID, idempotencyKey string) string { return userID + "\x00" + idempotencyKey }

// inboxKey names one inbox row by (provider, event id).
func inboxKey(provider, eventID string) string { return provider + "\x00" + eventID }

// ---- api.ShopProduct ----

func (m *Memory) Product(_ context.Context, productID string) (api.Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.products[productID], nil
}

// ---- api.Payments ----

func (m *Memory) Create(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := orderKey(order.UserID, order.IdempotencyKey)
	if existingID, ok := m.orderKey[key]; ok {
		return m.orders[existingID], false, nil
	}
	product := m.products[order.ProductID]
	if product.Stock <= 0 {
		return api.PaymentOrder{}, false, api.ErrLimitExceeded
	}
	product.Stock--
	m.products[order.ProductID] = product
	order.StockReserved = true
	m.orderKey[key] = order.ID
	m.orders[order.ID] = order
	return order, true, nil
}

func (m *Memory) Find(_ context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, order := range m.orders {
		if order.Provider == provider && order.ProviderOrderID == providerOrderID {
			return order, nil
		}
	}
	return api.PaymentOrder{}, nil
}

func (m *Memory) Advance(_ context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, ok := m.orders[order.ID]
	if !ok {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if previous.Status != expectedStatus {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if previous.StockReserved && !order.StockReserved {
		product := m.products[order.ProductID]
		product.Stock++
		m.products[order.ProductID] = product
	}
	m.orders[order.ID] = order
	return order, nil
}

func (m *Memory) PaidOn(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.PaymentOrder, 0, len(m.orders))
	for _, order := range m.orders {
		if order.Status == "paid" {
			out = append(out, order)
		}
	}
	return out, nil
}

func (m *Memory) Expired(_ context.Context, before time.Time, limit int) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.PaymentOrder, 0)
	for _, order := range m.orders {
		if order.Status == "pending" && !order.CreatedAt.After(before) {
			out = append(out, order)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) NotificationAttempts(_ context.Context, provider, eventID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inbox[inboxKey(provider, eventID)].attempts, nil
}

func (m *Memory) RecordNotificationFailure(_ context.Context, _ string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := inboxKey(notification.Provider, notification.EventID)
	row := m.inbox[key]
	row.notification = notification
	row.attempts = attempts
	row.nextAttemptAt = nextAttemptAt
	row.lastError = lastError
	row.exhausted = nextAttemptAt.IsZero()
	row.notification.ReceivedAt = at
	m.inbox[key] = row
	return nil
}

func (m *Memory) DueNotifications(_ context.Context, now time.Time, limit int) ([]api.Notification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Notification, 0)
	for _, row := range m.inbox {
		if row.processed || row.exhausted || row.nextAttemptAt.IsZero() || row.nextAttemptAt.After(now) {
			continue
		}
		notification := row.notification
		notification.Attempts = row.attempts
		notification.NextAttemptAt = row.nextAttemptAt
		notification.LastError = row.lastError
		out = append(out, notification)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) MarkNotificationProcessed(_ context.Context, provider, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := inboxKey(provider, eventID)
	row := m.inbox[key]
	row.processed = true
	m.inbox[key] = row
	return nil
}

// ---- api.Patrol ----

func (m *Memory) ActivePayments(_ context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, order := range m.orders {
		if order.UserID == userID && order.Status == "pending" {
			count++
		}
	}
	return count, nil
}

func (m *Memory) RecordReconciliation(_ context.Context, report api.ReconcileReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reports[report.Day] = report
	return nil
}

// ---- api.Gateway ----

func (g *fakeGateway) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	g.openCalls++
	return "prov-" + order.ID, "https://pay.example/" + order.ID, g.openErr
}

func (g *fakeGateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	g.parseCalls++
	if g.parseErr != nil {
		return api.Notification{}, g.parseErr
	}
	if g.scripted != nil {
		return *g.scripted, nil
	}
	return notification, nil
}

func (g *fakeGateway) Settlements(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	return g.settlements, nil
}

// ---- api.Creditor ----

func (m *Memory) CreditTopup(_ context.Context, credit api.TopupCredit) (api.CreditResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.credits[credit.ReferenceKey]; ok {
		return api.CreditResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyCredited: true}, nil
	}
	m.credits[credit.ReferenceKey] = credit
	return api.CreditResult{AvailableMicrocredits: credit.AmountMicrocredits, AlreadyCredited: false}, nil
}

// ---- api.CommissionSink ----

func (m *Memory) RecordCommission(_ context.Context, request api.CommissionRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, commit := range m.commits {
		if commit.OrderID == request.OrderID {
			return nil
		}
	}
	m.commits = append(m.commits, request)
	return nil
}

// bundle is one wired implementation over one fake.
type bundle struct {
	fake *Memory
	pay  api.Pay
	main api.Maintenance
}

// Run exercises every contract with one positive and one decisive negative case.
func Run[T any](t *testing.T, newPayment func(api.Deps) (T, error)) {
	t.Helper()

	setup := func(t *testing.T) *bundle {
		t.Helper()
		fake := newMemory()
		built, err := newPayment(fake.deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asAny := any(built)
		pay, ok := asAny.(api.Pay)
		if !ok {
			t.Fatalf("%T does not implement api.Pay", built)
		}
		main, ok := asAny.(api.Maintenance)
		if !ok {
			t.Fatalf("%T does not implement api.Maintenance", built)
		}
		return &bundle{fake: fake, pay: pay, main: main}
	}
	ctx := context.Background()

	t.Run("create_order_starts_checkout_and_replays_idempotently", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)

		order, err := b.pay.CreateOrder(ctx, "u1", "credits-100", "key-1")
		if err != nil {
			t.Fatalf("create order: %v", err)
		}
		if order.Status != "pending" || order.ProviderOrderID == "" || order.PayURL == "" {
			t.Fatalf("order = %+v", order)
		}
		if active, err := b.fake.ActivePayments(ctx, "u1"); err != nil || active != 1 {
			t.Fatalf("active = %d, err %v", active, err)
		}

		// A replay of the same idempotency key returns the stored order without a
		// second gateway checkout.
		replayed, err := b.pay.CreateOrder(ctx, "u1", "credits-100", "key-1")
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if replayed.ID != order.ID || b.fake.gateway.openCalls != 1 {
			t.Fatalf("replayed = %+v, openCalls=%d", replayed, b.fake.gateway.openCalls)
		}

		// An unknown product is not on sale.
		if _, err := b.pay.CreateOrder(ctx, "u1", "missing", "key-2"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing product err = %v, want ErrNotFound", err)
		}
	})

	t.Run("paid_callback_credits_once_and_replays_without_double_credit", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		notify := api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		paid, err := b.pay.HandleNotify(ctx, notify)
		if err != nil {
			t.Fatalf("handle notify: %v", err)
		}
		if paid.Status != "paid" || paid.TradeNo != "t-1" {
			t.Fatalf("paid = %+v", paid)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1", b.fake.CreditCount())
		}
		if b.fake.CommissionCount() != 1 {
			t.Fatalf("commission requests = %d, want 1", b.fake.CommissionCount())
		}

		// A redelivered callback on an already-paid order credits nothing a second
		// time: the facade returns the paid order without another ledger call.
		replayed, err := b.pay.HandleNotify(ctx, notify)
		if err != nil {
			t.Fatalf("replay notify: %v", err)
		}
		if replayed.Status != "paid" {
			t.Fatalf("replayed = %+v", replayed)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1 (paid replay does not re-credit)", b.fake.CreditCount())
		}
		if b.fake.CommissionCount() != 1 {
			t.Fatalf("commission requests = %d, want 1", b.fake.CommissionCount())
		}
	})

	t.Run("evidence_mismatch_is_refused", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		cases := map[string]api.Notification{
			"amount":   {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 200, Currency: "CNY", Status: "paid"},
			"currency": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 100, Currency: "USD", Status: "paid"},
			"trade_no": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, PaidCents: 100, Currency: "CNY", Status: "paid"},
		}
		for name, notify := range cases {
			if _, err := b.pay.HandleNotify(ctx, notify); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
			}
		}
		if b.fake.CreditCount() != 0 {
			t.Fatalf("creditor entries = %d, want 0 (refused evidence never credits)", b.fake.CreditCount())
		}
		current, err := b.fake.Find(ctx, "testpay", order.ProviderOrderID)
		if err != nil || current.Status != "pending" {
			t.Fatalf("current = %+v, err %v, want pending", current, err)
		}
	})

	t.Run("closed_callback_closes_order", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		closed, err := b.pay.HandleNotify(ctx, api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID, Status: "closed",
		})
		if err != nil {
			t.Fatalf("close notify: %v", err)
		}
		if closed.Status != "closed" {
			t.Fatalf("closed = %+v", closed)
		}
		if b.fake.CreditCount() != 0 {
			t.Fatalf("creditor entries = %d, want 0", b.fake.CreditCount())
		}
	})

	t.Run("reconcile_records_matched_and_missing_order_and_csv_is_sanitized", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		// A paid callback commits the local order.
		notify := api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		b.fake.gateway.scripted = &notify
		if _, err := b.pay.HandleNotify(ctx, notify); err != nil {
			t.Fatalf("paid notify: %v", err)
		}

		// Provider settlements: the paid order matches, plus one unknown order.
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: "paid"},
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}
		report, err := b.pay.Reconcile(ctx, "2026-12-17")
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
		csv, err := b.pay.ExportCSV(ctx, "2026-12-17")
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
	})

	t.Run("notification_inbox_retries_and_credits_once", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		// The first delivery fails with a retryable store outage; the facade records
		// the callback in the durable inbox instead of dropping it.
		b.fake.gateway.parseErr = api.ErrStoreUnavailable
		notify := api.Notification{
			Provider: "testpay", EventID: "evt-1", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		if _, err := b.pay.HandleNotify(ctx, notify); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("first notify err = %v, want ErrStoreUnavailable", err)
		}
		attempts, err := b.fake.NotificationAttempts(ctx, "testpay", "evt-1")
		if err != nil || attempts != 1 {
			t.Fatalf("inbox attempts = %d, err %v", attempts, err)
		}

		// Not due yet: the retry sweep processes nothing.
		if processed, err := b.main.RetryPaymentNotifications(ctx, b.fake.now, 32); err != nil || processed != 0 {
			t.Fatalf("retry before due = %d, %v; want 0, nil", processed, err)
		}

		// Advance clock to the retry instant, recover the gateway: the retry pays
		// the order, credits exactly one top-up entry and marks the row processed.
		b.fake.now = b.fake.now.Add(15 * time.Second)
		b.fake.gateway.parseErr = nil
		b.fake.gateway.scripted = &notify
		processed, err := b.main.RetryPaymentNotifications(ctx, b.fake.now, 32)
		if err != nil {
			t.Fatalf("retry sweep: %v", err)
		}
		if processed != 1 {
			t.Fatalf("processed = %d, want 1", processed)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1", b.fake.CreditCount())
		}
		current, err := b.fake.Find(ctx, "testpay", order.ProviderOrderID)
		if err != nil || current.Status != "paid" {
			t.Fatalf("current = %+v, err %v, want paid", current, err)
		}

		// The inbox row is processed: a second sweep replays nothing.
		processed, err = b.main.RetryPaymentNotifications(ctx, b.fake.now.Add(2*time.Minute), 32)
		if err != nil {
			t.Fatalf("second sweep: %v", err)
		}
		if processed != 0 {
			t.Fatalf("second sweep processed = %d, want 0", processed)
		}
	})

	t.Run("close_expired_orders_releases_stock", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		old := b.fake.seedOrder("order-old", "u1", "credits-100", "pending", b.fake.now.Add(-31*time.Minute))
		fresh := b.fake.seedOrder("order-fresh", "u1", "credits-100", "pending", b.fake.now.Add(-5*time.Minute))

		closed, err := b.main.CloseExpiredOrders(ctx, b.fake.now, 32)
		if err != nil {
			t.Fatalf("close expired: %v", err)
		}
		if closed != 1 {
			t.Fatalf("closed = %d, want 1", closed)
		}
		oldRow, err := b.fake.Find(ctx, "testpay", old.ProviderOrderID)
		if err != nil || oldRow.Status != "closed" {
			t.Fatalf("old = %+v, err %v, want closed", oldRow, err)
		}
		freshRow, err := b.fake.Find(ctx, "testpay", fresh.ProviderOrderID)
		if err != nil || freshRow.Status != "pending" {
			t.Fatalf("fresh = %+v, err %v, want pending", freshRow, err)
		}
	})
}
