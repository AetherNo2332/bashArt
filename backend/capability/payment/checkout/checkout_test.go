package checkout

import (
	"context"
	"errors"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

// fakePayments is a zero-IO implementation of the checkout persistence seam.
// It carries the same unique-key and status-guard semantics as the SQL adapter:
// (user_id, idempotency_key) is unique, conditional Advance moves only a
// still-expected row, and the ledger landing is idempotent per reference key.
type fakePayments struct {
	mu          sync.Mutex
	orders      map[string]api.PaymentOrder
	ordersByKey map[string]string
	entries     map[string]api.TopupCredit
	active      map[string]int64
	attempts    map[string]int
	inbox       map[string]api.Notification
}

func newFakePayments() *fakePayments {
	return &fakePayments{
		orders:      map[string]api.PaymentOrder{},
		ordersByKey: map[string]string{},
		entries:     map[string]api.TopupCredit{},
		active:      map[string]int64{},
		attempts:    map[string]int{},
		inbox:       map[string]api.Notification{},
	}
}

func keyOf(provider, providerOrderID string) string {
	return provider + "|" + providerOrderID
}

func (f *fakePayments) Create(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	userKey := order.UserID + "|" + order.IdempotencyKey
	if order.IdempotencyKey != "" {
		if id, ok := f.ordersByKey[userKey]; ok {
			return f.orders[id], false, nil
		}
	}
	stored := order
	stored.StockReserved = true
	f.orders[stored.ID] = stored
	f.ordersByKey[userKey] = stored.ID
	f.active[order.UserID]++
	return stored, true, nil
}

func (f *fakePayments) Find(_ context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, order := range f.orders {
		if order.Provider == provider && order.ProviderOrderID == providerOrderID {
			return order, nil
		}
	}
	return api.PaymentOrder{}, nil
}

func (f *fakePayments) Advance(_ context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.orders[order.ID]
	if !ok {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if current.StockReserved && !order.StockReserved {
		f.active[order.UserID]--
	}
	f.orders[order.ID] = order
	return order, nil
}

func (f *fakePayments) PaidOn(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.PaymentOrder
	for _, order := range f.orders {
		if order.Status == "paid" {
			out = append(out, order)
		}
	}
	return out, nil
}

func (f *fakePayments) Expired(_ context.Context, before time.Time, limit int) ([]api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.PaymentOrder
	for _, order := range f.orders {
		if order.Status == "pending" && !order.CreatedAt.After(before) {
			out = append(out, order)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakePayments) ActivePayments(_ context.Context, userID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active[userID], nil
}

func (f *fakePayments) NotificationAttempts(_ context.Context, provider, eventID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attempts[keyOf(provider, eventID)], nil
}

func (f *fakePayments) RecordNotificationFailure(_ context.Context, _ string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := keyOf(notification.Provider, notification.EventID)
	f.attempts[key] = attempts
	stored := notification
	stored.Attempts = attempts
	stored.NextAttemptAt = nextAttemptAt
	stored.LastError = lastError
	f.inbox[key] = stored
	return nil
}

func (f *fakePayments) DueNotifications(_ context.Context, now time.Time, limit int) ([]api.Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.Notification
	for _, notification := range f.inbox {
		if !notification.NextAttemptAt.IsZero() && !notification.NextAttemptAt.After(now) {
			out = append(out, notification)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].NextAttemptAt.Before(out[j].NextAttemptAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakePayments) MarkNotificationProcessed(_ context.Context, provider, eventID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.inbox, keyOf(provider, eventID))
	return nil
}

type fakeShop struct {
	products map[string]api.Product
}

func (s *fakeShop) Product(_ context.Context, productID string) (api.Product, error) {
	return s.products[productID], nil
}

type fakeGateway struct {
	mu          sync.Mutex
	scripted    *api.Notification
	settlements []api.PaymentOrder
	openErr     error
	parseErr    error
	openCalls   int
}

func (g *fakeGateway) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.openCalls++
	return "prov-" + order.ID, "https://pay.example/" + order.ID, g.openErr
}

func (g *fakeGateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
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

type fakePatrol struct {
	payments *fakePayments
	reports  []api.ReconcileReport
}

func (p *fakePatrol) ActivePayments(_ context.Context, userID string) (int64, error) {
	return p.payments.ActivePayments(context.Background(), userID)
}

func (p *fakePatrol) RecordReconciliation(_ context.Context, report api.ReconcileReport) error {
	p.reports = append(p.reports, report)
	return nil
}

type fakeCreditor struct {
	mu       sync.Mutex
	entries  map[string]api.TopupCredit
	failNext int
	calls    int
}

func (c *fakeCreditor) CreditTopup(_ context.Context, credit api.TopupCredit) (api.CreditResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.failNext > 0 {
		c.failNext--
		return api.CreditResult{}, api.ErrStoreUnavailable
	}
	if existing, ok := c.entries[credit.ReferenceKey]; ok {
		return api.CreditResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyCredited: true}, nil
	}
	c.entries[credit.ReferenceKey] = credit
	return api.CreditResult{AvailableMicrocredits: credit.AmountMicrocredits, AlreadyCredited: false}, nil
}

type fakeCommission struct {
	mu       sync.Mutex
	requests []api.CommissionRequest
	seen     map[string]bool
	err      error
}

func (c *fakeCommission) RecordCommission(_ context.Context, request api.CommissionRequest) error {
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

type harness struct {
	t          *T
	payments   *fakePayments
	shop       *fakeShop
	gateway    *fakeGateway
	patrol     *fakePatrol
	creditor   *fakeCreditor
	commission *fakeCommission
	now        time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	payments := newFakePayments()
	shop := &fakeShop{products: map[string]api.Product{}}
	gateway := &fakeGateway{}
	patrol := &fakePatrol{payments: payments}
	creditor := &fakeCreditor{entries: map[string]api.TopupCredit{}}
	commission := &fakeCommission{seen: map[string]bool{}}
	seq := 0
	newID := func() (string, error) {
		seq++
		return "order-" + strconv.Itoa(seq), nil
	}
	facade, err := New(Deps{
		Payments:    payments,
		Shop:        shop,
		Gateway:     gateway,
		Patrol:      patrol,
		Creditor:    creditor,
		Commissions: commission,
		Now:         func() time.Time { return now },
		NewID:       newID,
		Provider:    "testpay",
	})
	if err != nil {
		t.Fatalf("new checkout: %v", err)
	}
	return &harness{
		t:          facade,
		payments:   payments,
		shop:       shop,
		gateway:    gateway,
		patrol:     patrol,
		creditor:   creditor,
		commission: commission,
		now:        now,
	}
}

func (h *harness) seedProduct(t *testing.T, id string, stock int64, active bool) {
	t.Helper()
	var micro big.Int
	micro.SetInt64(1_000_000)
	h.shop.products[id] = api.Product{
		ID:           id,
		Name:         id,
		Microcredits: micro,
		PriceCents:   100,
		Currency:     "CNY",
		Stock:        stock,
		Active:       active,
		Kind:         "credits",
	}
}

// seedOrder stores one checkout directly and returns it, bypassing the gateway.
func (h *harness) seedOrder(t *testing.T, id, userID, productID, status string, createdAt time.Time) api.PaymentOrder {
	t.Helper()
	var micro big.Int
	micro.SetInt64(1_000_000)
	draft := api.PaymentOrder{
		ID:                   id,
		UserID:               userID,
		ProductID:            productID,
		Provider:             "testpay",
		AmountCents:          100,
		Currency:             "CNY",
		Status:               "pending",
		StockReserved:        true,
		CreditedMicrocredits: micro,
		CreatedAt:            createdAt,
		UpdatedAt:            createdAt,
	}
	stored, created, err := h.payments.Create(context.Background(), draft)
	if err != nil || !created {
		t.Fatalf("seed order %s: created=%v err=%v", id, created, err)
	}
	advanced := stored
	advanced.ProviderOrderID = "prov-" + id
	advanced.Status = status
	if status != "pending" {
		advanced.StockReserved = false
	}
	advanced.UpdatedAt = createdAt
	stored, err = h.payments.Advance(context.Background(), advanced, "pending")
	if err != nil {
		t.Fatalf("seed advance %s: %v", id, err)
	}
	return stored
}

func TestCreateOrder_HappyAndReplaysIdempotently(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)

	order, err := h.t.CreateOrder(ctx, "u1", "credits-100", "key-1")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if order.Status != "pending" || order.ProviderOrderID == "" || order.PayURL == "" {
		t.Fatalf("order = %+v", order)
	}
	if active, err := h.payments.ActivePayments(ctx, "u1"); err != nil || active != 1 {
		t.Fatalf("active = %d, err %v, want 1", active, err)
	}

	// Replaying the same idempotency key returns the stored order without a
	// second gateway checkout.
	replayed, err := h.t.CreateOrder(ctx, "u1", "credits-100", "key-1")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.ID != order.ID || h.gateway.openCalls != 1 {
		t.Fatalf("replayed = %+v, openCalls=%d", replayed, h.gateway.openCalls)
	}

	// Unknown and inactive products are not on sale.
	if _, err := h.t.CreateOrder(ctx, "u1", "missing", "key-2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing product err = %v, want ErrNotFound", err)
	}
	h.seedProduct(t, "inactive", 5, false)
	if _, err := h.t.CreateOrder(ctx, "u1", "inactive", "key-3"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("inactive product err = %v, want ErrNotFound", err)
	}
}

func TestHandleNotify_CreditsOnceAndReplays(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	notify := api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	paid, err := h.t.HandleNotify(ctx, notify)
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
	replayed, err := h.t.HandleNotify(ctx, notify)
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

func TestNotifyEvidenceMismatchIsRefused(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	cases := map[string]api.Notification{
		"amount":   {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 200, Currency: "CNY", Status: "paid"},
		"currency": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 100, Currency: "USD", Status: "paid"},
		"trade_no": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, PaidCents: 100, Currency: "CNY", Status: "paid"},
	}
	for name, notify := range cases {
		if _, err := h.t.HandleNotify(ctx, notify); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0 (refused evidence never credits)", h.creditor.calls)
	}
	current, err := h.payments.Find(ctx, "testpay", order.ProviderOrderID)
	if err != nil || current.Status != "pending" {
		t.Fatalf("current = %+v, err %v, want pending", current, err)
	}
}

func TestCloseFailedCallbackClosesOrder(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	closed, err := h.t.HandleNotify(ctx, api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID, Status: "closed",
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

func TestNotificationInbox_RetriesAndCreditsOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// The first delivery fails with a retryable store outage; the facade records
	// the callback in the durable inbox instead of dropping it.
	h.gateway.parseErr = api.ErrStoreUnavailable
	notify := api.Notification{
		Provider: "testpay", EventID: "evt-1", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	if _, err := h.t.HandleNotify(ctx, notify); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("first notify err = %v, want ErrStoreUnavailable", err)
	}
	attempts, err := h.payments.NotificationAttempts(ctx, "testpay", "evt-1")
	if err != nil || attempts != 1 {
		t.Fatalf("inbox attempts = %d, err %v", attempts, err)
	}

	// The retry sweep replays due rows. The gateway now parses cleanly; the row
	// is marked processed and the credit lands exactly once.
	h.gateway.parseErr = nil
	h.gateway.scripted = &notify
	processed, err := h.t.RetryPaymentNotifications(ctx, h.now.Add(time.Minute), 32)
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
	current, err := h.payments.Find(ctx, "testpay", order.ProviderOrderID)
	if err != nil || current.Status != "paid" {
		t.Fatalf("current = %+v, err %v, want paid", current, err)
	}

	// The inbox row is processed: a second sweep replays nothing.
	processed, err = h.t.RetryPaymentNotifications(ctx, h.now.Add(2*time.Minute), 32)
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if processed != 0 {
		t.Fatalf("second sweep processed = %d, want 0", processed)
	}
}

func TestCloseExpiredOrders_ReleasesStock(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	old := h.seedOrder(t, "order-old", "u1", "credits-100", "pending", h.now.Add(-31*time.Minute))
	fresh := h.seedOrder(t, "order-fresh", "u1", "credits-100", "pending", h.now.Add(-5*time.Minute))

	closed, err := h.t.CloseExpiredOrders(ctx, h.now, 32)
	if err != nil {
		t.Fatalf("close expired: %v", err)
	}
	if closed != 1 {
		t.Fatalf("closed = %d, want 1", closed)
	}
	oldRow, err := h.payments.Find(ctx, "testpay", old.ProviderOrderID)
	if err != nil || oldRow.Status != "closed" {
		t.Fatalf("old = %+v, err %v, want closed", oldRow, err)
	}
	freshRow, err := h.payments.Find(ctx, "testpay", fresh.ProviderOrderID)
	if err != nil || freshRow.Status != "pending" {
		t.Fatalf("fresh = %+v, err %v, want pending", freshRow, err)
	}
}

func TestReconcile_MatchedMissingAndCSV(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// Paid callback commits the local order.
	notify := api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	h.gateway.scripted = &notify
	if _, err := h.t.HandleNotify(ctx, notify); err != nil {
		t.Fatalf("paid notify: %v", err)
	}

	// Provider settlements: the paid order matches, plus one unknown order.
	h.gateway.settlements = []api.PaymentOrder{
		{Provider: "testpay", ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: "paid"},
		{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
	}
	report, err := h.t.Reconcile(ctx, "2026-12-17")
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
	csv := string(h.t.RenderCSV(report))
	if !strings.HasPrefix(csv, "day,kind,payment_order_id,detail\n") {
		t.Fatalf("csv header = %q", csv)
	}
	if strings.Contains(csv, "=HYPERLINK") {
		t.Fatalf("csv carried an unsanitized formula: %q", csv)
	}
}

func TestTwoStageCompensation_RetriesWithoutDoubleCredit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	// The ledger landing fails the first time: the order stays pending and no
	// second row is written when the callback is retried.
	h.creditor.failNext = 1
	notify := api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	h.gateway.scripted = &notify
	if _, err := h.t.HandleNotify(ctx, notify); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("first credit err = %v, want ErrStoreUnavailable", err)
	}
	current, err := h.payments.Find(ctx, "testpay", order.ProviderOrderID)
	if err != nil || current.Status != "pending" {
		t.Fatalf("current = %+v, err %v, want pending", current, err)
	}

	// Retry with a healthy creditor: the order settles and the credit lands once.
	if _, err := h.t.HandleNotify(ctx, notify); err != nil {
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
