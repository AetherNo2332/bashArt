// Package refund_test exercises the administrator order reversal axis through the
// public facade: the paid -> refunding -> refunded state machine, the storage
// reclaim seam and the idempotent replay/resume semantics. The fakes stand in for
// the persistence, catalogue and reclaim seams; no IO is touched.
package refund_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/refund"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// fakeTx is the inert transaction view the audit callback runs on in memory.
type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }

func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) { return emptyRows{}, nil }

type emptyRows struct{}

func (emptyRows) Next() bool        { return false }
func (emptyRows) Scan(...any) error { return nil }
func (emptyRows) Err() error       { return nil }
func (emptyRows) Close() error     { return nil }

type fakeOrders struct {
	mu     sync.Mutex
	orders map[string]api.PaymentOrder
}

func (f *fakeOrders) FindByID(_ context.Context, orderID string) (api.PaymentOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orders[orderID], nil
}

// AdvanceThen mirrors the store's conditional write: a still-expected row moves,
// the callback rides the same in-memory transaction, and a callback failure
// restores the previous row.
func (f *fakeOrders) AdvanceThen(_ context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	f.mu.Lock()
	previous, ok := f.orders[order.ID]
	if !ok {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if previous.Status != expectedStatus {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	f.orders[order.ID] = order
	f.mu.Unlock()

	if then != nil {
		if err := then(fakeTx{}); err != nil {
			f.mu.Lock()
			f.orders[order.ID] = previous
			f.mu.Unlock()
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

// AdvanceRefunded mirrors the terminal conditional write of the store.
func (f *fakeOrders) AdvanceRefunded(_ context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	f.mu.Lock()
	previous, ok := f.orders[order.ID]
	if !ok {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if previous.Status != expectedStatus {
		f.mu.Unlock()
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if !previous.PaidAt.IsZero() {
		order.PaidAt = previous.PaidAt
	}
	if !previous.CreditedAt.IsZero() {
		order.CreditedAt = previous.CreditedAt
	}
	f.orders[order.ID] = order
	f.mu.Unlock()

	if then != nil {
		if err := then(fakeTx{}); err != nil {
			f.mu.Lock()
			f.orders[order.ID] = previous
			f.mu.Unlock()
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

func (f *fakeOrders) snapshot(orderID string) api.PaymentOrder {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orders[orderID]
}

type fakeShop struct {
	mu       sync.Mutex
	products map[string]api.Product
}

func (f *fakeShop) Product(_ context.Context, productID string) (api.Product, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.products[productID], nil
}

type fakeReclaimer struct {
	mu         sync.Mutex
	records    map[string]api.StorageGrantReclaimRequest
	attempts   int
	failOnce   error
}

func (r *fakeReclaimer) RevokeStorageGrant(_ context.Context, request api.StorageGrantReclaimRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts++
	if r.failOnce != nil {
		err := r.failOnce
		r.failOnce = nil
		return err
	}
	r.records[request.ReferenceKey] = request
	return nil
}

func (r *fakeReclaimer) ReclaimCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.records)
}

func (r *fakeReclaimer) Attempts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts
}

func (r *fakeReclaimer) byReference(key string) (api.StorageGrantReclaimRequest, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	req, ok := r.records[key]
	return req, ok
}

type fakeAudit struct {
	mu      sync.Mutex
	entries []auditmodel.Entry
}

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.mu.Lock()
	a.entries = append(a.entries, entry)
	a.mu.Unlock()
	return nil
}

func (a *fakeAudit) Count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.entries)
}

func (a *fakeAudit) actionAt(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.entries[i].Action
}

type fixture struct {
	built     *refund.T
	orders    *fakeOrders
	shop      *fakeShop
	reclaimer *fakeReclaimer
	audit     *fakeAudit
	now       time.Time
}

func newFixture(t *testing.T, nilReclaimer bool) *fixture {
	t.Helper()
	orders := &fakeOrders{orders: map[string]api.PaymentOrder{}}
	shop := &fakeShop{products: map[string]api.Product{}}
	reclaimer := &fakeReclaimer{records: map[string]api.StorageGrantReclaimRequest{}}
	audit := &fakeAudit{}
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	var seq atomic.Int64
	deps := refund.Deps{
		Orders: orders,
		Shop:   shop,
		Audit:  audit,
		Now:    func() time.Time { return now },
		// NewID runs from the audit callback on the winner and on any resuming
		// runner, so the counter must be atomic; a plain int increment races.
		NewID: func() (string, error) {
			return fmt.Sprintf("audit-%d", seq.Add(1)), nil
		},
	}
	if !nilReclaimer {
		deps.Reclaimer = reclaimer
	}
	built, err := refund.New(deps)
	if err != nil {
		t.Fatalf("refund.New: %v", err)
	}
	return &fixture{built: built, orders: orders, shop: shop, reclaimer: reclaimer, audit: audit, now: now}
}

func seedPaidOrder(f *fixture, orderID, productID, kind string) {
	f.shop.products[productID] = api.Product{ID: productID, Kind: kind, Active: true}
	f.orders.orders[orderID] = api.PaymentOrder{
		ID: orderID, UserID: "u1", ProductID: productID, Provider: "testpay",
		AmountCents: 1000, Status: "paid", PaidAt: f.now, CreatedAt: f.now, UpdatedAt: f.now,
	}
}

func seedOrder(f *fixture, orderID, productID, kind, status string) {
	seedPaidOrder(f, orderID, productID, kind)
	order := f.orders.orders[orderID]
	order.Status = status
	f.orders.orders[orderID] = order
}

// TestRefund_StorageOrderReclaimsAndCompletes is the facade-edge happy path: a
// paid storage order moves to refunded, its grant is reclaimed once under the
// payment:<orderID> reference key, and both the initiate and complete audit
// entries are recorded.
func TestRefund_StorageOrderReclaimsAndCompletes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	seedPaidOrder(f, "o1", "p-storage", "storage")

	order, err := f.built.RefundOrder(ctx, "admin-1", "o1", api.RefundOrderRequest{Reason: "operator reversal"})
	if err != nil {
		t.Fatalf("RefundOrder: %v", err)
	}
	if order.Status != "refunded" {
		t.Fatalf("status = %q, want refunded", order.Status)
	}
	if order.RefundedBy != "admin-1" || order.RefundReason != "operator reversal" || order.RefundedAt.IsZero() {
		t.Fatalf("terminal refund facts = by %q reason %q at %v", order.RefundedBy, order.RefundReason, order.RefundedAt)
	}
	if got := f.reclaimer.ReclaimCount(); got != 1 {
		t.Fatalf("reclaim count = %d, want 1", got)
	}
	req, ok := f.reclaimer.byReference("payment:o1")
	if !ok {
		t.Fatal("reclaim recorded under payment:o1")
	}
	if req.RevokedBy != "admin-1" || req.Reason != "operator reversal" {
		t.Fatalf("reclaim request = %+v", req)
	}
	if f.audit.Count() != 2 {
		t.Fatalf("audit entries = %d, want 2", f.audit.Count())
	}
}

// TestRefund_ReplayIsIdempotent replays an already refunded order: no second
// reclaim and no second audit entry; the original receipt is returned unchanged.
func TestRefund_ReplayIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	seedPaidOrder(f, "o2", "p-storage", "storage")

	if _, err := f.built.RefundOrder(ctx, "admin-1", "o2", api.RefundOrderRequest{Reason: "first"}); err != nil {
		t.Fatalf("first RefundOrder: %v", err)
	}
	order, err := f.built.RefundOrder(ctx, "admin-1", "o2", api.RefundOrderRequest{Reason: "replay"})
	if err != nil {
		t.Fatalf("replay RefundOrder: %v", err)
	}
	if order.Status != "refunded" {
		t.Fatalf("status = %q, want refunded", order.Status)
	}
	if f.reclaimer.ReclaimCount() != 1 || f.reclaimer.Attempts() != 1 {
		t.Fatalf("reclaim count = %d attempts = %d, want 1/1", f.reclaimer.ReclaimCount(), f.reclaimer.Attempts())
	}
	if f.audit.Count() != 2 {
		t.Fatalf("audit entries = %d, want 2", f.audit.Count())
	}
}

// TestRefund_CreditsOrderRejected refuses a credits order before any state
// change: no reclaim, no audit, the order stays paid. The billing top-up
// reversal port does not exist yet, so this branch fails closed.
func TestRefund_CreditsOrderRejected(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	seedPaidOrder(f, "o3", "p-credits", "credits")

	_, err := f.built.RefundOrder(ctx, "admin-1", "o3", api.RefundOrderRequest{Reason: "reversal"})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if got := f.orders.snapshot("o3").Status; got != "paid" {
		t.Fatalf("order status = %q, want paid", got)
	}
	if f.reclaimer.ReclaimCount() != 0 {
		t.Fatalf("reclaim count = %d, want 0", f.reclaimer.ReclaimCount())
	}
	if f.audit.Count() != 0 {
		t.Fatalf("audit entries = %d, want 0", f.audit.Count())
	}
}

// TestRefund_NonPaidStatusRejected refuses every non-paid, non-refunding state:
// pending, closed and failed are illegal transitions, with no reclaim or audit.
func TestRefund_NonPaidStatusRejected(t *testing.T) {
	ctx := context.Background()
	for _, status := range []string{"pending", "closed", "failed"} {
		f := newFixture(t, false)
		seedOrder(f, "o-"+status, "p-storage", "storage", status)
		_, err := f.built.RefundOrder(ctx, "admin-1", "o-"+status, api.RefundOrderRequest{})
		if !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("status %q: err = %v, want ErrIllegalTransition", status, err)
		}
		if f.reclaimer.ReclaimCount() != 0 || f.audit.Count() != 0 {
			t.Fatalf("status %q: reclaim %d audit %d, want 0/0", status, f.reclaimer.ReclaimCount(), f.audit.Count())
		}
	}
}

// TestRefund_ReclaimFailureLeavesRefundingResumable: a failing reclaim leaves the
// order in refunding with the initiate audit recorded; a later retry re-runs the
// idempotent reclaim and completes the refund.
func TestRefund_ReclaimFailureLeavesRefundingResumable(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	f.reclaimer.failOnce = errors.New("quota service unavailable")
	seedPaidOrder(f, "o4", "p-storage", "storage")

	_, err := f.built.RefundOrder(ctx, "admin-1", "o4", api.RefundOrderRequest{Reason: "reversal"})
	if err == nil {
		t.Fatal("first RefundOrder = nil, want the classified reclaim failure")
	}
	if got := f.orders.snapshot("o4").Status; got != "refunding" {
		t.Fatalf("order status = %q, want refunding", got)
	}
	if f.reclaimer.ReclaimCount() != 0 || f.reclaimer.Attempts() != 1 {
		t.Fatalf("reclaim count = %d attempts = %d, want 0/1", f.reclaimer.ReclaimCount(), f.reclaimer.Attempts())
	}
	if f.audit.Count() != 1 {
		t.Fatalf("audit entries = %d, want 1 initiate entry", f.audit.Count())
	}

	order, err := f.built.RefundOrder(ctx, "admin-1", "o4", api.RefundOrderRequest{Reason: "reversal"})
	if err != nil {
		t.Fatalf("resume RefundOrder: %v", err)
	}
	if order.Status != "refunded" {
		t.Fatalf("status = %q, want refunded", order.Status)
	}
	if f.reclaimer.ReclaimCount() != 1 || f.reclaimer.Attempts() != 2 {
		t.Fatalf("reclaim count = %d attempts = %d, want 1/2", f.reclaimer.ReclaimCount(), f.reclaimer.Attempts())
	}
	if f.audit.Count() != 2 {
		t.Fatalf("audit entries = %d, want 2", f.audit.Count())
	}
}

// TestRefund_NilReclaimerFailsClosed: a storage order with no reclaim port
// cannot be refunded; the call refuses before any state change.
func TestRefund_NilReclaimerFailsClosed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, true)
	seedPaidOrder(f, "o5", "p-storage", "storage")

	_, err := f.built.RefundOrder(ctx, "admin-1", "o5", api.RefundOrderRequest{})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if got := f.orders.snapshot("o5").Status; got != "paid" {
		t.Fatalf("order status = %q, want paid", got)
	}
	if f.audit.Count() != 0 {
		t.Fatalf("audit entries = %d, want 0", f.audit.Count())
	}
}

// TestRefund_UnknownOrderNotFound returns the classified not-found error for an
// order id that does not exist.
func TestRefund_UnknownOrderNotFound(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)

	_, err := f.built.RefundOrder(ctx, "admin-1", "missing", api.RefundOrderRequest{})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// TestRefund_ConcurrentSingleWinner runs two refunds against the same paid order:
// the CAS admits one winner into refunding, the other observes the current row.
//
// Invariants pinned here: the order ends refunded and the grant is reclaimed
// exactly once under the payment:<id> reference key. The losing runner may read
// the row already in refunding and resume, which re-runs the idempotent reclaim,
// so Attempts can be 2; the provider-side record map still keeps one entry per
// reference key. We do not assert Attempts == 1 because that would rule out the
// D3 resume path that a real interleaving can take.
func TestRefund_ConcurrentSingleWinner(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	seedPaidOrder(f, "o6", "p-storage", "storage")

	const runners = 2
	var wg sync.WaitGroup
	errs := make([]error, runners)
	for i := 0; i < runners; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = f.built.RefundOrder(ctx, "admin-1", "o6", api.RefundOrderRequest{})
		}(i)
	}
	wg.Wait()

	if got := f.orders.snapshot("o6").Status; got != "refunded" {
		t.Fatalf("final status = %q, want refunded", got)
	}
	if f.reclaimer.ReclaimCount() != 1 {
		t.Fatalf("reclaim count = %d, want 1 (one entry per reference key)", f.reclaimer.ReclaimCount())
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("runner err = %v, want nil or ErrIllegalTransition", err)
		}
	}
}

// TestNew_RequiresPorts checks the constructor refuses the missing required ports
// instead of deferring a nil dereference to the first write.
func TestNew_RequiresPorts(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	newID := func() (string, error) { return "audit-1", nil }
	audit := &fakeAudit{}
	orders := &fakeOrders{orders: map[string]api.PaymentOrder{}}
	shop := &fakeShop{products: map[string]api.Product{}}

	for _, deps := range []refund.Deps{
		{Shop: shop, Audit: audit, Now: func() time.Time { return now }, NewID: newID},
		{Orders: orders, Audit: audit, Now: func() time.Time { return now }, NewID: newID},
		{Orders: orders, Shop: shop, Now: func() time.Time { return now }, NewID: newID},
		{Orders: orders, Shop: shop, Audit: audit, NewID: newID},
	} {
		if _, err := refund.New(deps); err == nil {
			t.Fatal("refund.New = nil, want the required-port validation error")
		}
	}
}
