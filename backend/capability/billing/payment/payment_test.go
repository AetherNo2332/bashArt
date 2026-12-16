package payment

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// fake is a zero-IO implementation of the five payment ports.
type fake struct {
	mu           sync.Mutex
	now          time.Time
	products     map[string]api.Product
	orders       map[string]api.PaymentOrder
	orderKeys    map[string]string
	refs         map[string]bool
	entries      []api.LedgerEntry
	available    int64
	settle       []api.PaymentOrder
	runs         []api.ReconcileReport
	seq          int
	parseErr     error
	commissioned []commissionCall
	notify       map[string]fakeNotification
}

// fakeNotification is one payment_notifications inbox row of the fake.
type fakeNotification struct {
	notification api.Notification
	status       string
}

type commissionCall struct {
	orderID          string
	referredUserID   string
	baseMicrocredits int64
}

func newFake() *fake {
	return &fake{
		now:       time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		products:  map[string]api.Product{},
		orders:    map[string]api.PaymentOrder{},
		orderKeys: map[string]string{},
		refs:      map[string]bool{},
		notify:    map[string]fakeNotification{},
	}
}

func (f *fake) Product(_ context.Context, productID string) (api.Product, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.products[productID], nil
}

func (f *fake) Create(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existing, ok := f.orderKeys[key]; ok {
		return f.orders[existing], false, nil
	}
	product := f.products[order.ProductID]
	if product.Stock <= 0 {
		return api.PaymentOrder{}, false, api.ErrLimitExceeded
	}
	product.Stock--
	f.products[order.ProductID] = product
	order.StockReserved = true
	f.orderKeys[key] = order.ID
	f.orders[order.ID] = order
	return order, true, nil
}

func (f *fake) Find(_ context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, order := range f.orders {
		if order.Provider == provider && order.ProviderOrderID == providerOrderID {
			return order, nil
		}
	}
	return api.PaymentOrder{}, nil
}

func (f *fake) Advance(_ context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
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
		product := f.products[current.ProductID]
		product.Stock++
		f.products[current.ProductID] = product
	}
	f.orders[order.ID] = order
	return order, nil
}

func (f *fake) CommitPaid(_ context.Context, order api.PaymentOrder, expectedStatus string, entry api.LedgerEntry) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.orders[order.ID]
	if !ok {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if order.TradeNo != "" {
		for id, other := range f.orders {
			if id != order.ID && other.Provider == order.Provider && other.TradeNo == order.TradeNo {
				return api.PaymentOrder{}, api.ErrInvalidRequest
			}
		}
	}
	if _, applied := f.applyLocked(entry, entry.AvailableDeltaMicrocredits); !applied {
		return api.PaymentOrder{}, api.ErrInvalidRequest
	}
	f.orders[order.ID] = order
	return order, nil
}

func (f *fake) PaidOn(_ context.Context, day string) ([]api.PaymentOrder, error) {
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return nil, err
	}
	end := start.AddDate(0, 0, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.PaymentOrder
	for _, order := range f.orders {
		if order.Status == "paid" && !order.UpdatedAt.Before(start) && order.UpdatedAt.Before(end) {
			out = append(out, order)
		}
	}
	return out, nil
}

func (f *fake) NotificationAttempts(_ context.Context, provider, eventID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.notify[provider+"\x00"+eventID]
	if !ok {
		return 0, nil
	}
	return row.notification.Attempts, nil
}

func (f *fake) RecordNotificationFailure(_ context.Context, _ string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := notification.Provider + "\x00" + notification.EventID
	row, ok := f.notify[key]
	if !ok {
		row = fakeNotification{notification: api.Notification{
			Provider: notification.Provider, EventID: notification.EventID, ReceivedAt: at,
		}}
	}
	row.status = "failed"
	if nextAttemptAt.IsZero() {
		row.status = "exhausted"
	}
	row.notification.ProviderOrderID = notification.ProviderOrderID
	row.notification.Signature = notification.Signature
	row.notification.Raw = append([]byte(nil), notification.Raw...)
	row.notification.Attempts = attempts
	row.notification.NextAttemptAt = nextAttemptAt
	row.notification.LastError = lastError
	f.notify[key] = row
	return nil
}

func (f *fake) DueNotifications(_ context.Context, now time.Time, limit int) ([]api.Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var due []api.Notification
	for _, row := range f.notify {
		if row.status != "failed" || row.notification.NextAttemptAt.IsZero() || row.notification.NextAttemptAt.After(now) {
			continue
		}
		due = append(due, row.notification)
	}
	if limit > 0 && len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

func (f *fake) MarkNotificationProcessed(_ context.Context, provider, eventID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := provider + "\x00" + eventID
	row, ok := f.notify[key]
	if !ok {
		return nil
	}
	row.status = "processed"
	row.notification.NextAttemptAt = time.Time{}
	row.notification.LastError = ""
	f.notify[key] = row
	return nil
}

func (f *fake) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	return "provider-" + order.ID, "https://pay.test/" + order.ID, nil
}

func (f *fake) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	if f.parseErr != nil {
		return api.Notification{}, f.parseErr
	}
	notification.Provider = "testpay"
	notification.EventID = "event-" + notification.ProviderOrderID
	if notification.Status == "" {
		notification.Status = "paid"
	}
	return notification, nil
}

func (f *fake) Settlements(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]api.PaymentOrder, len(f.settle))
	copy(out, f.settle)
	return out, nil
}

func (f *fake) ActivePayments(_ context.Context, userID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, order := range f.orders {
		if order.UserID == userID && order.Status == "pending" {
			total++
		}
	}
	return total, nil
}

func (f *fake) RecordReconciliation(_ context.Context, report api.ReconcileReport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, report)
	return nil
}

func (f *fake) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, _ big.Int) (api.Account, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	account, applied := f.applyLocked(entry, availableDelta)
	return account, applied, nil
}

func (f *fake) applyLocked(entry api.LedgerEntry, availableDelta big.Int) (api.Account, bool) {
	if f.refs[entry.ReferenceKey] {
		return api.Account{}, false
	}
	f.refs[entry.ReferenceKey] = true
	f.available += availableDelta.Int64()
	entry.AvailableAfterMicrocredits = bigOf(f.available)
	f.entries = append(f.entries, entry)
	return api.Account{AvailableMicrocredits: bigOf(f.available)}, true
}

func (f *fake) CommissionForOrder(_ context.Context, orderID, referredUserID string, baseMicrocredits big.Int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commissioned = append(f.commissioned, commissionCall{orderID: orderID, referredUserID: referredUserID, baseMicrocredits: baseMicrocredits.Int64()})
	return nil
}

func (f *fake) nextID() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return "pay-" + strings.Repeat("0", 4-len(itoa(f.seq))) + itoa(f.seq), nil
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func newPayment(t *testing.T) (*T, *fake) {
	t.Helper()
	f := newFake()
	f.products["p1"] = api.Product{ID: "p1", Name: "starter", PriceCents: 1000, Currency: "CNY", Stock: 10, Active: true, Microcredits: bigOf(500)}
	inner, err := New(Deps{
		Payments:  f,
		Shop:      f,
		Gateway:   f,
		Patrol:    f,
		Referrals: f,
		Provider:  "testpay",
		Now:       func() time.Time { return f.now },
		NewID:     f.nextID,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, f
}

// TestCreateOrder_RefusesTheSixthActiveOrder is the per-user cap gate.
func TestCreateOrder_RefusesTheSixthActiveOrder(t *testing.T) {
	inner, _ := newPayment(t)
	for i := 0; i < MaxActiveOrdersPerUser; i++ {
		if _, err := inner.CreateOrder(context.Background(), "u1", "p1", "key-"+itoa(i)); err != nil {
			t.Fatalf("order %d: %v", i+1, err)
		}
	}
	if _, err := inner.CreateOrder(context.Background(), "u1", "p1", "key-sixth"); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("want ErrLimitExceeded, got %v", err)
	}
	if _, err := inner.CreateOrder(context.Background(), "u2", "p1", "key-u2"); err != nil {
		t.Fatalf("another user was blocked: %v", err)
	}
}

// TestCreateOrder_RejectsUnknownAndInactiveProducts keeps the catalog honest.
func TestCreateOrder_RejectsUnknownAndInactiveProducts(t *testing.T) {
	inner, f := newPayment(t)
	if _, err := inner.CreateOrder(context.Background(), "u1", "missing", "k"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	inactive := f.products["p1"]
	inactive.Active = false
	f.products["p1"] = inactive
	if _, err := inner.CreateOrder(context.Background(), "u1", "p1", "k2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// TestHandleNotify_RefusesAnOversizeBody is the 1MB gate.
func TestHandleNotify_RefusesAnOversizeBody(t *testing.T) {
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(context.Background(), "u1", "p1", "k")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	raw := make([]byte, MaxNotifyBodyBytes+1)
	if _, err := inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: order.ProviderOrderID, Signature: "s", Raw: raw,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if len(f.entries) != 0 {
		t.Fatalf("an oversize callback credited %d entries", len(f.entries))
	}
}

// TestHandleNotify_RejectsABadSignature keeps a forged callback out.
func TestHandleNotify_RejectsABadSignature(t *testing.T) {
	inner, f := newPayment(t)
	order, _ := inner.CreateOrder(context.Background(), "u1", "p1", "k")
	f.parseErr = api.ErrSignatureInvalid
	if _, err := inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: order.ProviderOrderID, Signature: "forged", Raw: []byte("{}"),
	}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("want ErrSignatureInvalid, got %v", err)
	}
}

// TestHandleNotify_SameCallbackConcurrentlyCreditsOnce is the reference_key gate.
func TestHandleNotify_SameCallbackConcurrentlyCreditsOnce(t *testing.T) {
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(context.Background(), "u1", "p1", "k")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	notification := api.Notification{
		ProviderOrderID: order.ProviderOrderID,
		TradeNo:         "trade-1",
		PaidCents:       order.AmountCents,
		Currency:        order.Currency,
		Signature:       "good",
		Raw:             []byte("{}"),
	}
	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if _, err := inner.HandleNotify(context.Background(), notification); err != nil {
				t.Errorf("notify: %v", err)
			}
		}()
	}
	wg.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.entries) != 1 {
		t.Fatalf("ledger rows = %d, want exactly 1", len(f.entries))
	}
	if f.available != 500 {
		t.Fatalf("balance = %d, want 500", f.available)
	}
	for _, row := range f.orders {
		if row.Status != "paid" {
			t.Fatalf("order status = %q", row.Status)
		}
	}
}

// TestHandleNotify_ClosesAnUnpaidOrderAndReturnsItsStock is the 关单回退 gate.
func TestHandleNotify_ClosesAnUnpaidOrderAndReturnsItsStock(t *testing.T) {
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(context.Background(), "u1", "p1", "k")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if f.products["p1"].Stock != 9 {
		t.Fatalf("stock after create = %d", f.products["p1"].Stock)
	}
	closed, err := inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: order.ProviderOrderID, Signature: "good", Status: "closed", Raw: []byte("{}"),
	})
	if err != nil {
		t.Fatalf("notify: %v", err)
	}
	if closed.Status != "closed" || closed.StockReserved {
		t.Fatalf("closed row = %+v", closed)
	}
	if f.products["p1"].Stock != 10 {
		t.Fatalf("stock after close = %d, want 10", f.products["p1"].Stock)
	}
	if len(f.entries) != 0 {
		t.Fatalf("a closed order credited %d entries", len(f.entries))
	}
}

// TestReconcile_FlagsMissingCreditAndStoresTheRun is the T+1 report.
func TestReconcile_FlagsMissingCreditAndStoresTheRun(t *testing.T) {
	inner, f := newPayment(t)
	paid, err := inner.CreateOrder(context.Background(), "u1", "p1", "paid")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: paid.ProviderOrderID, TradeNo: "trade-paid",
		PaidCents: paid.AmountCents, Currency: paid.Currency, Signature: "good", Raw: []byte("{}"),
	}); err != nil {
		t.Fatalf("notify: %v", err)
	}
	pending, err := inner.CreateOrder(context.Background(), "u2", "p1", "pending")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	f.settle = []api.PaymentOrder{
		{ProviderOrderID: paid.ProviderOrderID, AmountCents: 1000, Status: "paid"},
		{ProviderOrderID: pending.ProviderOrderID, AmountCents: 1000, Status: "paid"},
		{ProviderOrderID: "unknown-ref", AmountCents: 1000, Status: "paid"},
	}
	report, err := inner.Reconcile(context.Background(), "2026-12-13")
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Checked != 3 || report.Mismatched != 2 {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Items) != 3 {
		t.Fatalf("items = %v", report.Items)
	}
	if !strings.HasPrefix(report.Items[1], "missing_credit|") {
		t.Fatalf("second item = %q", report.Items[1])
	}
	if len(f.runs) != 1 || f.runs[0].RunID != report.RunID {
		t.Fatalf("run not recorded: %+v", f.runs)
	}
	if _, err := inner.Reconcile(context.Background(), "13/12/2026"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("a malformed day was accepted: %v", err)
	}
}

// TestNew_RequiresPorts proves the constructor fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	partial := Deps{Payments: newFake(), Shop: newFake(), Gateway: newFake(), Patrol: newFake()}
	if _, err := New(partial); err == nil {
		t.Fatal("missing referrals accepted")
	}
	noProvider := Deps{Payments: newFake(), Shop: newFake(), Gateway: newFake(), Patrol: newFake(), Referrals: newFake()}
	if _, err := New(noProvider); err == nil {
		t.Fatal("missing provider accepted")
	}
}

// TestExportLimits_AreDocumented keeps the caps visible in one place.
func TestExportLimits_AreDocumented(t *testing.T) {
	if MaxActiveOrdersPerUser != 5 || MaxNotifyBodyBytes != 1<<20 || MaxExportRows != 10000 {
		t.Fatalf("caps drifted: %d %d %d", MaxActiveOrdersPerUser, MaxNotifyBodyBytes, MaxExportRows)
	}
}

// TestHandleNotify_RejectsAmountMismatch is the paid-evidence gate: a signed
// callback that collected a different amount than the order charges nothing.
func TestHandleNotify_RejectsAmountMismatch(t *testing.T) {
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(context.Background(), "u1", "p1", "k-amount")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-amount",
		PaidCents: order.AmountCents - 1, Currency: order.Currency, Signature: "good", Raw: []byte("{}"),
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if len(f.entries) != 0 || f.available != 0 {
		t.Fatalf("a mismatched callback moved money: entries=%d available=%d", len(f.entries), f.available)
	}
	if f.orders[order.ID].Status != "pending" {
		t.Fatalf("order status = %q, want pending", f.orders[order.ID].Status)
	}
}

// TestHandleNotify_RejectsCurrencyMismatch is the currency half of the gate.
func TestHandleNotify_RejectsCurrencyMismatch(t *testing.T) {
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(context.Background(), "u1", "p1", "k-currency")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = inner.HandleNotify(context.Background(), api.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-currency",
		PaidCents: order.AmountCents, Currency: "USD", Signature: "good", Raw: []byte("{}"),
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if len(f.entries) != 0 || f.available != 0 {
		t.Fatalf("a wrong-currency callback moved money: entries=%d available=%d", len(f.entries), f.available)
	}
	if f.orders[order.ID].Status != "pending" {
		t.Fatalf("order status = %q, want pending", f.orders[order.ID].Status)
	}
}

// TestHandleNotify_TradeNoReplayCreditsOnce pins the trade-number contract: a
// missing trade_no is refused, the same callback replays without a second
// credit, another order cannot reuse the trade number and an already-paid
// order refuses a different trade number.
func TestHandleNotify_TradeNoReplayCreditsOnce(t *testing.T) {
	ctx := context.Background()
	inner, f := newPayment(t)
	order, err := inner.CreateOrder(ctx, "u1", "p1", "k-trade")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := inner.HandleNotify(ctx, api.Notification{
		ProviderOrderID: order.ProviderOrderID, PaidCents: order.AmountCents, Currency: order.Currency,
		Signature: "good", Raw: []byte("{}"),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing trade_no: want ErrInvalidRequest, got %v", err)
	}
	notification := api.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-1",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte("{}"),
	}
	paid, err := inner.HandleNotify(ctx, notification)
	if err != nil {
		t.Fatalf("notify: %v", err)
	}
	if paid.Status != "paid" || paid.TradeNo != "trade-1" || paid.PaidCents != order.AmountCents {
		t.Fatalf("paid order = %+v", paid)
	}
	replay, err := inner.HandleNotify(ctx, notification)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay.Status != "paid" || len(f.entries) != 1 || f.available != 500 {
		t.Fatalf("replay = %+v, entries=%d available=%d, want one credit of 500", replay, len(f.entries), f.available)
	}

	other, err := inner.CreateOrder(ctx, "u2", "p1", "k-other")
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if _, err := inner.HandleNotify(ctx, api.Notification{
		ProviderOrderID: other.ProviderOrderID, TradeNo: "trade-1",
		PaidCents: other.AmountCents, Currency: other.Currency, Signature: "good", Raw: []byte("{}"),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("reused trade_no: want ErrInvalidRequest, got %v", err)
	}
	if f.orders[other.ID].Status != "pending" || len(f.entries) != 1 {
		t.Fatalf("a reused trade_no credited another order: status=%q entries=%d", f.orders[other.ID].Status, len(f.entries))
	}
	if _, err := inner.HandleNotify(ctx, api.Notification{
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-2",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte("{}"),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("different trade_no on a paid order: want ErrInvalidRequest, got %v", err)
	}
	if len(f.entries) != 1 || f.available != 500 {
		t.Fatalf("a different trade_no moved money: entries=%d available=%d", len(f.entries), f.available)
	}
	if len(f.commissioned) == 0 || f.commissioned[0].orderID != order.ID || f.commissioned[0].baseMicrocredits != 500 {
		t.Fatalf("referral commission was not handed the paid order: %+v", f.commissioned)
	}
}
