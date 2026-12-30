package checkout

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	affiliateapi "bashart/backend/capability/affiliate/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/payment/api"
	internal "bashart/backend/capability/payment/checkout/internal"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// fakePayments is a zero-IO implementation of the checkout persistence seam.
// It carries the same unique-key and status-guard semantics as the SQL adapter:
// (user_id, idempotency_key) is unique, conditional Advance moves only a
// still-expected row, and the ledger landing is idempotent per reference key.
type fakePayments struct {
	mu          sync.Mutex
	orders      map[string]api.PaymentOrder
	ordersByKey map[string]string
	entries     map[string]billingapi.TopupEntry
	active      map[string]int64
	attempts    map[string]int
	inbox       map[string]api.Notification
	calls       *callLog
}

// callLog records the ordered side-effect calls of one harness so a test can
// prove the provider query happens before any local state change.
type callLog struct {
	mu      sync.Mutex
	entries []string
}

func (c *callLog) add(entry string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, entry)
}

func (c *callLog) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.entries...)
}

func (c *callLog) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

func newFakePayments() *fakePayments {
	return &fakePayments{
		orders:      map[string]api.PaymentOrder{},
		ordersByKey: map[string]string{},
		entries:     map[string]billingapi.TopupEntry{},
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
	return f.AdvanceThen(context.Background(), order, expectedStatus, nil)
}

// AdvanceThen applies the conditional write and then the governance callback;
// a callback failure restores the previous row and the reserved stock unit, the
// in-memory analogue of the store's single transaction.
func (f *fakePayments) AdvanceThen(_ context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	f.calls.add("payments.advance")
	f.mu.Lock()
	current, ok := f.orders[order.ID]
	if !ok {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	released := current.StockReserved && !order.StockReserved
	if released {
		f.active[order.UserID]--
	}
	f.orders[order.ID] = order
	f.mu.Unlock()

	if then != nil {
		if err := then(inertTx{}); err != nil {
			f.mu.Lock()
			f.orders[order.ID] = current
			if released {
				f.active[order.UserID]++
			}
			f.mu.Unlock()
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

// inertTx is the transaction view the fake hands to a governance callback: the
// fake writes nothing through it.
type inertTx struct{}

func (inertTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }

func (inertTx) Query(context.Context, string, ...any) (tx.Rows, error) { return inertRows{}, nil }

type inertRows struct{}

func (inertRows) Next() bool        { return false }
func (inertRows) Scan(...any) error { return nil }
func (inertRows) Err() error        { return nil }
func (inertRows) Close() error      { return nil }

// FindByID resolves one order by identity; a missing id is the zero order.
func (f *fakePayments) FindByID(_ context.Context, orderID string) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orders[orderID], nil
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
	mu             sync.Mutex
	scripted       *api.Notification
	settlements    []api.PaymentOrder
	settlementsErr error
	queryOrder     *api.PaymentOrder
	queryErr       error
	openErr        error
	parseErr       error
	closeErr       error
	afterQuery     func()
	openCalls      int
	queryCalls     int
	closeCalls     int
	calls          *callLog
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
	if g.settlementsErr != nil {
		return nil, g.settlementsErr
	}
	return g.settlements, nil
}

func (g *fakeGateway) Query(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.queryCalls++
	g.calls.add("gateway.query")
	if g.queryErr != nil {
		return api.PaymentOrder{}, g.queryErr
	}
	var answer api.PaymentOrder
	if g.queryOrder != nil {
		answer = *g.queryOrder
		if answer.ProviderOrderID == "" {
			answer.ProviderOrderID = order.ProviderOrderID
		}
		if answer.Provider == "" {
			answer.Provider = order.Provider
		}
	}
	// afterQuery lets a test simulate another writer winning between the
	// provider answer and the local conditional advance.
	if g.afterQuery != nil {
		g.afterQuery()
	}
	return answer, nil
}

func (g *fakeGateway) Close(_ context.Context, _ api.PaymentOrder) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closeCalls++
	g.calls.add("gateway.close")
	return g.closeErr
}

// fakeAudit records the governance entries appended inside a write and can fail
// the append, which is how the rollback of a write is exercised.
type fakeAudit struct {
	mu      sync.Mutex
	entries []auditmodel.Entry
	err     error
}

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, entry)
	return nil
}

func (a *fakeAudit) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.entries)
}

func (a *fakeAudit) last() auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.entries) == 0 {
		return auditmodel.Entry{}
	}
	return a.entries[len(a.entries)-1]
}

type fakePatrol struct {
	payments *fakePayments
	reports  []api.ReconcileReport
	claims   map[string]api.ReconciliationClaim
	fails    []fakeReconcileFailure
	// claimErr, when set, is returned by ClaimReconciliation to model a live
	// lease conflict or a store failure.
	claimErr error
	// failClaim, when set, is the claim a Finish/Fail mismatches against, to
	// prove the facade surfaces a fencing conflict rather than overwriting.
	failClaim api.ReconciliationClaim
}

type fakeReconcileFailure struct {
	claim   api.ReconciliationClaim
	code    string
	summary string
}

func (p *fakePatrol) ActivePayments(_ context.Context, userID string) (int64, error) {
	return p.payments.ActivePayments(context.Background(), userID)
}

func (p *fakePatrol) ClaimReconciliation(_ context.Context, day, provider, runID string) (api.ReconciliationClaim, error) {
	if p.claimErr != nil {
		return api.ReconciliationClaim{}, p.claimErr
	}
	if p.claims == nil {
		p.claims = map[string]api.ReconciliationClaim{}
	}
	if _, ok := p.claims[day]; ok {
		return api.ReconciliationClaim{}, api.ErrReconciliationRunning
	}
	claim := api.ReconciliationClaim{RunID: runID, Day: day, Provider: provider, AttemptCount: 1}
	p.claims[day] = claim
	return claim, nil
}

// FinishReconciliation stores the report and runs the governance callback; a
// callback failure stores nothing, mirroring the store's single transaction.
// A claim that does not match the held claim returns the fencing conflict.
func (p *fakePatrol) FinishReconciliation(_ context.Context, claim api.ReconciliationClaim, report api.ReconcileReport, then func(tx.Tx) error) error {
	if p.failClaim.RunID != "" && claim.RunID != p.failClaim.RunID {
		return api.ErrReconciliationFenced
	}
	if then != nil {
		if err := then(inertTx{}); err != nil {
			return err
		}
	}
	delete(p.claims, claim.Day)
	p.reports = append(p.reports, report)
	return nil
}

// FailReconciliation records the failure against the held claim; a mismatched
// claim returns the fencing conflict.
func (p *fakePatrol) FailReconciliation(_ context.Context, claim api.ReconciliationClaim, code, summary string) error {
	if p.failClaim.RunID != "" && claim.RunID != p.failClaim.RunID {
		return api.ErrReconciliationFenced
	}
	p.fails = append(p.fails, fakeReconcileFailure{claim: claim, code: code, summary: summary})
	delete(p.claims, claim.Day)
	return nil
}

type fakeCreditor struct {
	mu       sync.Mutex
	entries  map[string]billingapi.TopupEntry
	failNext int
	calls    int
}

func (c *fakeCreditor) CreditTopup(_ context.Context, credit billingapi.TopupEntry) (billingapi.TopupResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.failNext > 0 {
		c.failNext--
		return billingapi.TopupResult{}, api.ErrStoreUnavailable
	}
	if existing, ok := c.entries[credit.ReferenceKey]; ok {
		return billingapi.TopupResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyCredited: true}, nil
	}
	c.entries[credit.ReferenceKey] = credit
	return billingapi.TopupResult{AvailableMicrocredits: credit.AmountMicrocredits, AlreadyCredited: false}, nil
}

type fakeCommission struct {
	mu       sync.Mutex
	requests []affiliateapi.CommissionForOrderRequest
	seen     map[string]bool
	err      error
}

func (c *fakeCommission) RecordCommission(_ context.Context, request affiliateapi.CommissionForOrderRequest) error {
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

type fakeStorageGrant struct {
	mu       sync.Mutex
	requests []storagequotaapi.IssueGrantRequest
	seen     map[string]bool
	err      error
	calls    int
}

func (g *fakeStorageGrant) IssueStorageGrant(_ context.Context, request storagequotaapi.IssueGrantRequest) (api.StorageGrantResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.err != nil {
		return api.StorageGrantResult{}, g.err
	}
	if g.seen[request.ReferenceKey] {
		return api.StorageGrantResult{AlreadyIssued: true}, nil
	}
	g.seen[request.ReferenceKey] = true
	g.requests = append(g.requests, request)
	return api.StorageGrantResult{}, nil
}

type harness struct {
	t          *T
	payments   *fakePayments
	shop       *fakeShop
	gateway    *fakeGateway
	patrol     *fakePatrol
	creditor   *fakeCreditor
	commission *fakeCommission
	storage    *fakeStorageGrant
	audit      *fakeAudit
	calls      *callLog
	now        time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	calls := &callLog{}
	payments := newFakePayments()
	payments.calls = calls
	shop := &fakeShop{products: map[string]api.Product{}}
	gateway := &fakeGateway{}
	gateway.calls = calls
	patrol := &fakePatrol{payments: payments}
	creditor := &fakeCreditor{entries: map[string]billingapi.TopupEntry{}}
	commission := &fakeCommission{seen: map[string]bool{}}
	storage := &fakeStorageGrant{seen: map[string]bool{}}
	audit := &fakeAudit{}
	seq := 0
	newID := func() (string, error) {
		seq++
		return "order-" + strconv.Itoa(seq), nil
	}
	facade, err := New(Deps{
		Payments:     payments,
		Shop:         shop,
		Gateway:      gateway,
		Patrol:       patrol,
		Creditor:     creditor,
		Commissions:  commission,
		StorageGrant: storage,
		Audit:        audit,
		Now:          func() time.Time { return now },
		NewID:        newID,
		Provider:     "testpay",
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
		storage:    storage,
		audit:      audit,
		calls:      calls,
		now:        now,
	}
}

func (h *harness) seedProduct(t *testing.T, id string, stock int64, active bool) {
	t.Helper()
	h.shop.products[id] = api.Product{
		ID:           id,
		Name:         id,
		Microcredits: 1_000_000,
		PriceCents:   100,
		Currency:     "CNY",
		Stock:        stock,
		Active:       active,
		Kind:         "credits",
	}
}

// seedStorageProduct seeds one storage entitlement product with its byte and
// duration entitlement; it carries no credited microcredits.
func (h *harness) seedStorageProduct(t *testing.T, id string, stock int64, active bool, bytes, days int64) {
	t.Helper()
	h.shop.products[id] = api.Product{
		ID:           id,
		Name:         id,
		Kind:         "storage",
		PriceCents:   100,
		Currency:     "CNY",
		Stock:        stock,
		Active:       active,
		StorageBytes: bytes,
		StorageDays:  days,
	}
}

// seedOrder stores one checkout directly and returns it, bypassing the gateway.
func (h *harness) seedOrder(t *testing.T, id, userID, productID, status string, createdAt time.Time) api.PaymentOrder {
	t.Helper()
	draft := api.PaymentOrder{
		ID:                   id,
		UserID:               userID,
		ProductID:            productID,
		Provider:             "testpay",
		AmountCents:          100,
		Currency:             "CNY",
		Status:               "pending",
		StockReserved:        true,
		CreditedMicrocredits: 1_000_000,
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
	if paid.PaidAt.IsZero() || paid.CreditedAt.IsZero() || !paid.PaidAt.Equal(paid.CreditedAt) {
		t.Fatalf("paid timestamps = paid_at %v credited_at %v, want both set to now", paid.PaidAt, paid.CreditedAt)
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
	if replayed.Status != "paid" || !replayed.PaidAt.Equal(paid.PaidAt) || !replayed.CreditedAt.Equal(paid.CreditedAt) {
		t.Fatalf("replayed = %+v, want the original timestamps preserved", replayed)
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

// TestCreateOrder_StorageOnSaleWhenGrantPortWired proves a storage product can
// be ordered once the storagequota ledger seam is injected: the reservation and
// gateway checkout run the same path as a credits product.
func TestCreateOrder_StorageOnSaleWhenGrantPortWired(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedStorageProduct(t, "storage-100gb", 10, true, 100<<30, 30)

	order, err := h.t.CreateOrder(ctx, "u1", "storage-100gb", "key-1")
	if err != nil {
		t.Fatalf("create storage order: %v", err)
	}
	if order.Status != "pending" || order.ProviderOrderID == "" || order.PayURL == "" {
		t.Fatalf("order = %+v", order)
	}
}

// TestHandleNotify_StorageProductGrantsOnceAndReplays proves a paid storage
// order lands one storagequota grant with the product's bytes and duration under
// reference key payment:<orderID>, and a redelivered callback writes nothing a
// second time.
func TestHandleNotify_StorageProductGrantsOnceAndReplays(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedStorageProduct(t, "storage-100gb", 10, true, 100<<30, 30)
	order := h.seedOrder(t, "order-1", "u1", "storage-100gb", "pending", h.now)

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
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0 (a storage product grants capacity, not credits)", h.creditor.calls)
	}
	if h.storage.calls != 1 || len(h.storage.requests) != 1 {
		t.Fatalf("grant calls = %d, requests = %d, want 1", h.storage.calls, len(h.storage.requests))
	}
	grant := h.storage.requests[0]
	if grant.UserID != "u1" || grant.PaymentOrderID != order.ID || grant.ProductID != "storage-100gb" ||
		grant.ProductName != "storage-100gb" || grant.Bytes != 100<<30 || grant.DurationDays != 30 ||
		grant.ReferenceKey != "payment:"+order.ID || grant.Source != storagequotaapi.GrantSourcePayment ||
		grant.CreatedBy != internal.GrantCreatedByPayment {
		t.Fatalf("grant = %+v", grant)
	}

	// A redelivered callback on the already-paid order issues no second grant.
	replayed, err := h.t.HandleNotify(ctx, notify)
	if err != nil {
		t.Fatalf("replay notify: %v", err)
	}
	if replayed.Status != "paid" {
		t.Fatalf("replayed = %+v", replayed)
	}
	if h.storage.calls != 1 || len(h.storage.requests) != 1 {
		t.Fatalf("grant calls = %d, requests = %d, want 1 (replay does not re-grant)", h.storage.calls, len(h.storage.requests))
	}
}

// TestHandleNotify_StorageProductEarnsNoCommission proves a paid storage
// entitlement order never reaches the affiliate commission seam: the kind gate
// sits in checkout, the seam itself stays kind-neutral and receives no Kind
// field. The paid order still grants its capacity, and a redelivered callback
// does not commission the order a second time.
func TestHandleNotify_StorageProductEarnsNoCommission(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedStorageProduct(t, "storage-100gb", 10, true, 100<<30, 30)
	order := h.seedOrder(t, "order-1", "u1", "storage-100gb", "pending", h.now)

	notify := api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	paid, err := h.t.HandleNotify(ctx, notify)
	if err != nil {
		t.Fatalf("handle notify: %v", err)
	}
	if paid.Status != "paid" {
		t.Fatalf("paid = %+v", paid)
	}
	if len(h.storage.requests) != 1 {
		t.Fatalf("grant requests = %d, want 1", len(h.storage.requests))
	}
	if len(h.commission.requests) != 0 {
		t.Fatalf("commission requests = %+v, want none for a storage order", h.commission.requests)
	}

	// Replay: still no second grant and still no commission.
	if _, err := h.t.HandleNotify(ctx, notify); err != nil {
		t.Fatalf("replay notify: %v", err)
	}
	if len(h.storage.requests) != 1 {
		t.Fatalf("grant requests = %d, want 1 on replay", len(h.storage.requests))
	}
	if len(h.commission.requests) != 0 {
		t.Fatalf("commission requests = %+v, want none on replay", h.commission.requests)
	}
}

// TestCreateOrder_CopiesProductNameSnapshot proves the order line copies the
// catalogue name at checkout. A later catalogue rename never rewrites the
// existing order, which keeps showing the name the buyer saw at the time.
func TestCreateOrder_CopiesProductNameSnapshot(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	seed := h.shop.products["credits-100"]
	seed.Name = "Starter Pack"
	h.shop.products["credits-100"] = seed

	order, err := h.t.CreateOrder(ctx, "u1", "credits-100", "key-1")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if order.ProductName != "Starter Pack" {
		t.Fatalf("ProductName = %q, want the catalogue name copied at checkout", order.ProductName)
	}

	// The catalogue is renamed after checkout; the stored order keeps the snapshot.
	renamed := h.shop.products["credits-100"]
	renamed.Name = "Renamed Pack"
	h.shop.products["credits-100"] = renamed
	stored, err := h.payments.FindByID(ctx, order.ID)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	if stored.ProductName != "Starter Pack" {
		t.Fatalf("stored ProductName = %q, want the old snapshot %q", stored.ProductName, "Starter Pack")
	}
}

// TestHandleNotify_StorageGrantFailureKeepsOrderPendingForRetry proves a transient
// ledger failure leaves the order pending: the callback is retried, and the
// second healthy call issues the grant exactly once.
func TestHandleNotify_StorageGrantFailureKeepsOrderPendingForRetry(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedStorageProduct(t, "storage-100gb", 10, true, 100<<30, 30)
	order := h.seedOrder(t, "order-1", "u1", "storage-100gb", "pending", h.now)

	notify := api.Notification{
		Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
		TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
	}
	h.storage.err = api.ErrStoreUnavailable
	if _, err := h.t.HandleNotify(ctx, notify); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("first grant err = %v, want ErrStoreUnavailable", err)
	}
	current, err := h.payments.Find(ctx, "testpay", order.ProviderOrderID)
	if err != nil || current.Status != "pending" {
		t.Fatalf("current = %+v, err %v, want pending", current, err)
	}

	h.storage.err = nil
	if _, err := h.t.HandleNotify(ctx, notify); err != nil {
		t.Fatalf("retry grant: %v", err)
	}
	if h.storage.calls != 2 || len(h.storage.requests) != 1 {
		t.Fatalf("grant calls = %d, requests = %d, want 2 calls / 1 row", h.storage.calls, len(h.storage.requests))
	}
}

// TestCreateOrder_StorageRefusedWithoutGrantPort proves the fail-closed seam:
// with no storage-grant port injected, a storage product is refused before any
// order or stock is written.
func TestCreateOrder_StorageRefusedWithoutGrantPort(t *testing.T) {
	payments := newFakePayments()
	shop := &fakeShop{products: map[string]api.Product{
		"storage-100gb": {
			ID: "storage-100gb", Name: "storage-100gb", Kind: "storage",
			PriceCents: 100, Currency: "CNY", Stock: 10, Active: true,
			StorageBytes: 100 << 30, StorageDays: 30,
		},
	}}
	gateway := &fakeGateway{}
	patrol := &fakePatrol{payments: payments}
	creditor := &fakeCreditor{entries: map[string]billingapi.TopupEntry{}}
	commission := &fakeCommission{seen: map[string]bool{}}
	facade, err := New(Deps{
		Payments:     payments,
		Shop:         shop,
		Gateway:      gateway,
		Patrol:       patrol,
		Creditor:     creditor,
		Commissions:  commission,
		StorageGrant: nil,
		Audit:        &fakeAudit{},
		Now:          time.Now,
		NewID:        func() (string, error) { return "order-1", nil },
		Provider:     "testpay",
	})
	if err != nil {
		t.Fatalf("new checkout: %v", err)
	}
	if _, err := facade.CreateOrder(context.Background(), "u1", "storage-100gb", "key-1"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("storage order err = %v, want ErrInvalidRequest", err)
	}
	if active, _ := payments.ActivePayments(context.Background(), "u1"); active != 0 {
		t.Fatalf("active = %d, want 0 (refused product reserves no stock)", active)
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

func TestReconcile_MatchedAndMissing(t *testing.T) {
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
}

// TestReconcile_ConflictWhenClaimLive proves a held lease refuses the scheduled
// run up front: no report is stored and no failure is recorded for the
// in-flight attempt.
func TestReconcile_ConflictWhenClaimLive(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.patrol.claimErr = api.ErrReconciliationRunning

	if _, err := h.t.Reconcile(ctx, "2026-12-17"); !errors.Is(err, api.ErrReconciliationRunning) {
		t.Fatalf("reconcile err = %v, want ErrReconciliationRunning", err)
	}
	if len(h.patrol.reports) != 0 || len(h.patrol.fails) != 0 {
		t.Fatalf("reports=%d fails=%d, want none", len(h.patrol.reports), len(h.patrol.fails))
	}
}

// TestReconcile_FailureRecordsClassifiedFailure proves a provider-unavailable
// comparison ends the held claim in the failed state with the closed
// provider_unavailable code, and stores no successful report or audit.
func TestReconcile_FailureRecordsClassifiedFailure(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.gateway.settlementsErr = api.ErrGatewayUnavailable

	if _, err := h.t.Reconcile(ctx, "2026-12-17"); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("reconcile err = %v, want ErrGatewayUnavailable", err)
	}
	if len(h.patrol.fails) != 1 {
		t.Fatalf("fails = %d, want 1", len(h.patrol.fails))
	}
	fail := h.patrol.fails[0]
	if fail.code != string(api.ReconciliationFailureProviderUnavailable) {
		t.Fatalf("failure code = %q, want provider_unavailable", fail.code)
	}
	if fail.summary == "" {
		t.Fatal("failure summary is empty")
	}
	if len(h.patrol.reports) != 0 || h.audit.count() != 0 {
		t.Fatalf("reports=%d audit=%d, want none", len(h.patrol.reports), h.audit.count())
	}
}

// TestAdminRunReconciliation_FailureRecordsAndSkipsAudit proves the audited path
// records the failed attempt and writes neither a report nor a governance entry
// when the comparison fails.
func TestAdminRunReconciliation_FailureRecordsAndSkipsAudit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.gateway.settlementsErr = api.ErrGatewayUnavailable

	if _, err := h.t.AdminRunReconciliation(ctx, "admin-1", "2026-12-17", "testpay"); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("admin reconcile err = %v, want ErrGatewayUnavailable", err)
	}
	if len(h.patrol.fails) != 1 || h.patrol.fails[0].code != string(api.ReconciliationFailureProviderUnavailable) {
		t.Fatalf("fails = %+v, want one provider_unavailable", h.patrol.fails)
	}
	if h.audit.count() != 0 || len(h.patrol.reports) != 0 {
		t.Fatalf("audit=%d reports=%d, want none", h.audit.count(), len(h.patrol.reports))
	}
}

// TestAdminRunReconciliation_FencingConflictSurvives proves a finish that loses
// the lease surfaces the fencing conflict instead of being masked as a store
// failure.
func TestAdminRunReconciliation_FencingConflictSurvives(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.gateway.settlements = []api.PaymentOrder{
		{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
	}
	h.patrol.failClaim = api.ReconciliationClaim{RunID: "stale", Day: "2026-12-17"}

	if _, err := h.t.AdminRunReconciliation(ctx, "admin-1", "2026-12-17", "testpay"); !errors.Is(err, api.ErrReconciliationFenced) {
		t.Fatalf("admin reconcile err = %v, want ErrReconciliationFenced", err)
	}
	if h.audit.count() != 0 || len(h.patrol.reports) != 0 {
		t.Fatalf("audit=%d reports=%d, want none after fencing", h.audit.count(), len(h.patrol.reports))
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

// TestNew_RequiresAuditSink proves an administrator write can never be wired
// without a governance sink: the facade refuses the missing port instead of
// skipping the audit append at write time.
func TestNew_RequiresAuditSink(t *testing.T) {
	_, err := New(Deps{
		Payments:    newFakePayments(),
		Shop:        &fakeShop{products: map[string]api.Product{}},
		Gateway:     &fakeGateway{},
		Patrol:      &fakePatrol{},
		Creditor:    &fakeCreditor{entries: map[string]billingapi.TopupEntry{}},
		Commissions: &fakeCommission{seen: map[string]bool{}},
		Now:         time.Now,
		NewID:       func() (string, error) { return "id", nil },
		Provider:    "testpay",
	})
	if err == nil {
		t.Fatal("New accepted a nil Audit sink")
	}
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
}

// TestAdminWrite_RequiresActorAndTouchesNothing proves the actor gate runs
// before any store or provider call: an empty actor is refused, and nothing is
// credited, closed, reconciled or audited.
func TestAdminWrite_RequiresActorAndTouchesNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)

	if _, err := h.t.AdminRunReconciliation(ctx, " ", "2026-12-17", ""); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("reconcile err = %v, want ErrInvalidRequest", err)
	}
	if _, err := h.t.AdminQueryOrder(ctx, "", order.ID); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("query err = %v, want ErrInvalidRequest", err)
	}
	if _, err := h.t.AdminCloseOrder(ctx, "", order.ID); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("close err = %v, want ErrInvalidRequest", err)
	}
	if h.audit.count() != 0 || h.gateway.queryCalls != 0 || len(h.patrol.reports) != 0 {
		t.Fatalf("audit=%d queryCalls=%d reports=%d, want none", h.audit.count(), h.gateway.queryCalls, len(h.patrol.reports))
	}
	if current := h.payments.orders[order.ID]; current.Status != "pending" {
		t.Fatalf("order = %+v, want pending", current)
	}
}

// TestAdminQueryOrder_CreditsPaidEvidenceOnceAndAudits proves the administrator
// query reuses the callback credit rule (evidence gate, one ledger landing) and
// writes one governance entry inside the same advance; a terminal order is a
// no-op that asks nothing and audits nothing.
func TestAdminQueryOrder_CreditsPaidEvidenceOnceAndAudits(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "paid", TradeNo: "t-1", PaidCents: 100, Currency: "CNY"}

	paid, err := h.t.AdminQueryOrder(ctx, " admin-1 ", order.ID)
	if err != nil {
		t.Fatalf("admin query: %v", err)
	}
	if paid.Status != "paid" || paid.TradeNo != "t-1" || paid.PaidAt.IsZero() {
		t.Fatalf("paid = %+v", paid)
	}
	if h.creditor.calls != 1 || len(h.commission.requests) != 1 {
		t.Fatalf("creditor calls = %d, commissions = %d, want 1 and 1", h.creditor.calls, len(h.commission.requests))
	}
	entry := h.audit.last()
	if h.audit.count() != 1 || entry.ActorUserID != "admin-1" || entry.Action != "payment.admin_order_query" ||
		entry.TargetType != "payment_order" || entry.TargetID != order.ID ||
		entry.Metadata["from_status"] != "pending" || entry.Metadata["to_status"] != "paid" ||
		entry.Metadata["trade_no"] != "t-1" || entry.RequestID == "" {
		t.Fatalf("audit = %+v (count %d)", entry, h.audit.count())
	}

	calls := h.gateway.queryCalls
	again, err := h.t.AdminQueryOrder(ctx, "admin-1", order.ID)
	if err != nil || again.Status != "paid" {
		t.Fatalf("terminal query = %+v, err %v", again, err)
	}
	if h.gateway.queryCalls != calls || h.audit.count() != 1 || h.creditor.calls != 1 {
		t.Fatalf("terminal query was not a no-op: calls %d (was %d), audit %d, credential calls %d",
			h.gateway.queryCalls, calls, h.audit.count(), h.creditor.calls)
	}

	// A provider answer naming another order is refused: the accounting never
	// follows the provider onto a different order.
	other := h.seedOrder(t, "order-2", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{ProviderOrderID: "prov-someone-else", Status: "paid",
		TradeNo: "t-2", PaidCents: 100, Currency: "CNY"}
	if _, err := h.t.AdminQueryOrder(ctx, "admin-1", other.ID); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("mismatched provider answer err = %v, want ErrInvalidRequest", err)
	}
	if current := h.payments.orders[other.ID]; current.Status != "pending" {
		t.Fatalf("other order = %+v, want pending", current)
	}
}

// TestAdminQueryOrder_FailsClosedWhenProviderUnavailable proves an unreachable
// provider leaves the order pending and reports the unavailable sentinel.
func TestAdminQueryOrder_FailsClosedWhenProviderUnavailable(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryErr = errors.New("provider timeout")

	if _, err := h.t.AdminQueryOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("query err = %v, want ErrGatewayUnavailable", err)
	}
	if current := h.payments.orders[order.ID]; current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if h.audit.count() != 0 || h.creditor.calls != 0 {
		t.Fatalf("audit = %d credits = %d, want none", h.audit.count(), h.creditor.calls)
	}
}

// TestAdminQueryOrder_UnknownToProviderLeavesOrderPending proves the provider's
// empty "does not know this order" answer is a no-op: the pending order stays
// pending with its stock, and no credit, close or audit entry is written.
func TestAdminQueryOrder_UnknownToProviderLeavesOrderPending(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.calls.reset()

	settled, err := h.t.AdminQueryOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin query: %v", err)
	}
	if settled.Status != "pending" || !settled.StockReserved {
		t.Fatalf("settled = %+v, want pending with stock reserved", settled)
	}
	if current := h.payments.orders[order.ID]; current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if h.audit.count() != 0 || h.creditor.calls != 0 || h.gateway.closeCalls != 0 {
		t.Fatalf("audit=%d credits=%d close=%d, want none", h.audit.count(), h.creditor.calls, h.gateway.closeCalls)
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query"}) {
		t.Fatalf("call order = %v, want only gateway.query", got)
	}
}

// TestAdminQueryOrder_UnknownOrderIsNotFound proves an unknown identity is
// reported before the provider is asked.
func TestAdminQueryOrder_UnknownOrderIsNotFound(t *testing.T) {
	h := newHarness(t)
	if _, err := h.t.AdminQueryOrder(context.Background(), "admin-1", "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if h.gateway.queryCalls != 0 {
		t.Fatalf("provider query calls = %d, want 0", h.gateway.queryCalls)
	}
}

// TestAdminCloseOrder_PaidEvidenceCreditsInsteadOfClosing is the safety
// invariant of the close action: an order the channel reports as paid is
// credited, never closed.
func TestAdminCloseOrder_PaidEvidenceCreditsInsteadOfClosing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "paid", TradeNo: "t-1", PaidCents: 100, Currency: "CNY"}
	h.calls.reset()

	credited, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin close: %v", err)
	}
	if credited.Status != "paid" {
		t.Fatalf("close of a paid order = %+v, want paid", credited)
	}
	entry := h.audit.last()
	if h.audit.count() != 1 || entry.Action != "payment.admin_order_close" ||
		entry.Metadata["to_status"] != "paid" || entry.Metadata["trade_no"] != "t-1" {
		t.Fatalf("audit = %+v", entry)
	}
	if h.creditor.calls != 1 {
		t.Fatalf("creditor calls = %d, want 1", h.creditor.calls)
	}
	if h.gateway.closeCalls != 0 {
		t.Fatalf("upstream close calls = %d, want 0 on the paid branch", h.gateway.closeCalls)
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query", "payments.advance"}) {
		t.Fatalf("close call order = %v, want gateway.query before payments.advance", got)
	}
}

// TestAdminCloseOrder_ClosesUnpaidOrderAndReleasesStock proves the explicit
// "not paid / unknown to the provider" answer closes the order locally and
// returns its stock unit, audited in the same write.
func TestAdminCloseOrder_ClosesUnpaidOrderAndReleasesStock(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	activeBefore, err := h.payments.ActivePayments(ctx, "u1")
	if err != nil || activeBefore != 1 {
		t.Fatalf("active = %d, err %v, want 1", activeBefore, err)
	}
	h.calls.reset()

	closed, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin close: %v", err)
	}
	if closed.Status != "closed" || closed.StockReserved {
		t.Fatalf("closed = %+v", closed)
	}
	active, err := h.payments.ActivePayments(ctx, "u1")
	if err != nil || active != 0 {
		t.Fatalf("active = %d, err %v, want 0 (the reserved unit returns)", active, err)
	}
	entry := h.audit.last()
	if h.audit.count() != 1 || entry.Action != "payment.admin_order_close" ||
		entry.Metadata["from_status"] != "pending" || entry.Metadata["to_status"] != "closed" {
		t.Fatalf("audit = %+v", entry)
	}
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0", h.creditor.calls)
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query", "gateway.close", "payments.advance"}) {
		t.Fatalf("close call order = %v, want query, upstream close, local advance", got)
	}

	// A repeated close of the now terminal order changes nothing and audits
	// nothing.
	if _, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID); err != nil {
		t.Fatalf("repeat close: %v", err)
	}
	if h.audit.count() != 1 {
		t.Fatalf("audit count = %d, want 1", h.audit.count())
	}
}

// TestAdminCloseOrder_FailsClosedWhenProviderUnavailable proves a close refuses
// to run on an unknown channel state: the order stays pending with its stock.
func TestAdminCloseOrder_FailsClosedWhenProviderUnavailable(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryErr = errors.New("provider timeout")
	h.calls.reset()

	if _, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("close err = %v, want ErrGatewayUnavailable", err)
	}
	current := h.payments.orders[order.ID]
	if current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if active, _ := h.payments.ActivePayments(ctx, "u1"); active != 1 {
		t.Fatalf("active = %d, want 1", active)
	}
	if h.audit.count() != 0 {
		t.Fatalf("audit count = %d, want 0", h.audit.count())
	}
	// The provider was asked and refused to answer: no local advance ran.
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query"}) {
		t.Fatalf("fail-closed call order = %v, want only gateway.query", got)
	}
}

// TestAdminCloseOrder_CloseTransportFailureFailsClosed proves a failing upstream
// cancel keeps the order pending with its stock: the capability must not drop a
// payment the channel may still collect just because the cancel call errored.
func TestAdminCloseOrder_CloseTransportFailureFailsClosed(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.closeErr = api.ErrGatewayUnavailable
	h.calls.reset()

	if _, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("close err = %v, want ErrGatewayUnavailable", err)
	}
	current := h.payments.orders[order.ID]
	if current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if active, _ := h.payments.ActivePayments(ctx, "u1"); active != 1 {
		t.Fatalf("active = %d, want 1", active)
	}
	if h.audit.count() != 0 {
		t.Fatalf("audit count = %d, want 0", h.audit.count())
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query", "gateway.close"}) {
		t.Fatalf("fail-closed call order = %v, want query then close", got)
	}
}

// TestAdminCloseOrder_UnsupportedCancelProceedsToLocalClose proves a channel
// that has no cancel endpoint (ErrUnsupportedOperation) does not block the local
// close: the order was never collected, so the reserved stock still returns.
func TestAdminCloseOrder_UnsupportedCancelProceedsToLocalClose(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.closeErr = api.ErrUnsupportedOperation
	h.calls.reset()

	closed, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin close: %v", err)
	}
	if closed.Status != "closed" || closed.StockReserved {
		t.Fatalf("closed = %+v, want closed with stock released", closed)
	}
	if active, _ := h.payments.ActivePayments(ctx, "u1"); active != 0 {
		t.Fatalf("active = %d, want 0", active)
	}
	if h.audit.count() != 1 {
		t.Fatalf("audit count = %d, want 1", h.audit.count())
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query", "gateway.close", "payments.advance"}) {
		t.Fatalf("close call order = %v, want query, cancel, local advance", got)
	}
}

// TestGatewayPort_PinsUpstreamSeam pins the provider ABI shape: the seam exposes
// Open, Parse, Settlements, Query and the unpaid-branch cancel Close. There is
// no separate CloseOrder/Release/Refund method on the seam: a paid order is
// credited through the creditor, and the upstream cancel runs only on the
// local-close branch of the admin close action.
func TestGatewayPort_PinsUpstreamSeam(t *testing.T) {
	typ := reflect.TypeOf((*gateway)(nil)).Elem()
	names := make([]string, 0, typ.NumMethod())
	for i := 0; i < typ.NumMethod(); i++ {
		names = append(names, typ.Method(i).Name)
	}
	want := []string{"Close", "Open", "Parse", "Query", "Settlements"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("gateway port methods = %v, want %v", names, want)
	}
}

// TestAdminCloseOrder_ClosedEvidenceCloses proves a channel "closed" answer
// takes the local close path rather than the credit path, and that a channel
// still reporting "pending" is the documented "explicitly not paid" answer: the
// order is closed locally and its stock unit returns.
func TestAdminCloseOrder_ClosedEvidenceCloses(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "closed"}

	closed, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin close: %v", err)
	}
	if closed.Status != "closed" {
		t.Fatalf("closed = %+v", closed)
	}
	if h.creditor.calls != 0 || h.audit.count() != 1 {
		t.Fatalf("creditor calls = %d audit = %d, want 0 and 1", h.creditor.calls, h.audit.count())
	}

	// A channel that still holds the order unpaid is a known "not paid" state.
	pending := h.seedOrder(t, "order-2", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "pending"}
	stopped, err := h.t.AdminCloseOrder(ctx, "admin-1", pending.ID)
	if err != nil {
		t.Fatalf("admin close of a pending channel order: %v", err)
	}
	if stopped.Status != "closed" || stopped.StockReserved {
		t.Fatalf("closed pending-channel order = %+v", stopped)
	}
	if h.creditor.calls != 0 || h.audit.count() != 2 {
		t.Fatalf("creditor calls = %d audit = %d, want 0 and 2", h.creditor.calls, h.audit.count())
	}
}

// TestAdminQueryOrder_ClosedEvidenceClosesAndAudits proves the query action's
// closed/failed branch reuses the close rule: the order becomes closed, the
// stock unit returns and one audit entry records the state change.
func TestAdminQueryOrder_ClosedEvidenceClosesAndAudits(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "closed"}
	h.calls.reset()

	closed, err := h.t.AdminQueryOrder(ctx, "admin-1", order.ID)
	if err != nil {
		t.Fatalf("admin query of closed order: %v", err)
	}
	if closed.Status != "closed" || closed.StockReserved {
		t.Fatalf("closed = %+v", closed)
	}
	if h.creditor.calls != 0 {
		t.Fatalf("creditor calls = %d, want 0", h.creditor.calls)
	}
	if h.gateway.closeCalls != 0 {
		t.Fatalf("upstream close calls = %d, want 0 on the query action", h.gateway.closeCalls)
	}
	entry := h.audit.last()
	if h.audit.count() != 1 || entry.Action != "payment.admin_order_query" ||
		entry.TargetID != order.ID || entry.Metadata["from_status"] != "pending" ||
		entry.Metadata["to_status"] != "closed" {
		t.Fatalf("audit = %+v (count %d)", entry, h.audit.count())
	}
	if got := h.calls.snapshot(); !reflect.DeepEqual(got, []string{"gateway.query", "payments.advance"}) {
		t.Fatalf("query call order = %v, want gateway.query before payments.advance", got)
	}
}

// TestAdminCloseOrder_RefusesWhenAnotherWriterWonTheRace proves the conditional
// advance is the final gate: if another path (a paid callback or query) moved
// the order between this action's read and its write, the close returns the
// classified conflict and writes no audit entry. The winner's paid state is not
// overwritten.
func TestAdminCloseOrder_RefusesWhenAnotherWriterWonTheRace(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.gateway.queryOrder = &api.PaymentOrder{Status: "closed"}
	h.gateway.afterQuery = func() {
		h.payments.mu.Lock()
		defer h.payments.mu.Unlock()
		winner := h.payments.orders[order.ID]
		winner.Status = "paid"
		winner.TradeNo = "t-winner"
		winner.StockReserved = false
		h.payments.orders[order.ID] = winner
	}
	h.calls.reset()

	if _, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("raced close err = %v, want ErrIllegalTransition", err)
	}
	if h.audit.count() != 0 || h.creditor.calls != 0 {
		t.Fatalf("raced close wrote audit=%d creditor=%d, want none", h.audit.count(), h.creditor.calls)
	}
	if current := h.payments.orders[order.ID]; current.Status != "paid" || current.TradeNo != "t-winner" {
		t.Fatalf("order = %+v, want the winner's paid state preserved", current)
	}
}

// TestAdminRunReconciliation_AuditsInTheRunTransaction proves a manual run
// records the report and its governance entry together, and that a failed audit
// append leaves no run behind.
func TestAdminRunReconciliation_AuditsInTheRunTransaction(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	h.gateway.settlements = []api.PaymentOrder{
		{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
	}

	report, err := h.t.AdminRunReconciliation(ctx, "admin-1", " 2026-12-17 ", "testpay")
	if err != nil {
		t.Fatalf("admin reconcile: %v", err)
	}
	if report.Day != "2026-12-17" || report.Checked != 1 || report.Mismatched != 1 || report.RunID == "" {
		t.Fatalf("report = %+v", report)
	}
	if len(h.patrol.reports) != 1 {
		t.Fatalf("stored reports = %d, want 1", len(h.patrol.reports))
	}
	entry := h.audit.last()
	if h.audit.count() != 1 || entry.Action != "payment.admin_reconciliation_run" ||
		entry.TargetType != "payment_reconciliation_run" || entry.TargetID != report.RunID ||
		entry.Metadata["day"] != "2026-12-17" || entry.Metadata["mismatched"] != "1" ||
		entry.Metadata["provider"] != "testpay" {
		t.Fatalf("audit = %+v", entry)
	}

	// A failed audit append rolls the run back: nothing is stored and the caller
	// sees a classified store failure.
	h.audit.err = errors.New("audit journal down")
	if _, err := h.t.AdminRunReconciliation(ctx, "admin-1", "2026-12-18", "testpay"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("reconcile with a failing audit err = %v, want ErrStoreUnavailable", err)
	}
	if len(h.patrol.reports) != 1 {
		t.Fatalf("stored reports = %d, want 1", len(h.patrol.reports))
	}
}

// TestAdminWrite_AuditFailureRollsTheOrderWriteBack proves the order write and
// its audit row are one unit of work: a failed append leaves the order pending
// with its reserved stock.
func TestAdminWrite_AuditFailureRollsTheOrderWriteBack(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.seedProduct(t, "credits-100", 10, true)
	order := h.seedOrder(t, "order-1", "u1", "credits-100", "pending", h.now)
	h.audit.err = errors.New("audit journal down")

	if _, err := h.t.AdminCloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("close err = %v, want ErrStoreUnavailable", err)
	}
	current := h.payments.orders[order.ID]
	if current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if active, _ := h.payments.ActivePayments(ctx, "u1"); active != 1 {
		t.Fatalf("active = %d, want 1", active)
	}
	if h.audit.count() != 0 {
		t.Fatalf("audit count = %d, want 0", h.audit.count())
	}
}
