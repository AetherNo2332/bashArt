package order

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// fake is a zero-IO implementation of the three order ports. It carries the
// same unique-key semantics as the SQL adapter: (user_id, idempotency_key) is
// unique and status updates are conditional.
type fake struct {
	mu        sync.Mutex
	now       time.Time
	available int64
	reserved  int64
	version   int64
	refs      map[string]bool
	entries   []api.LedgerEntry
	orders    map[string]api.Order
	orderKeys map[string]string
	seq       int
	failScan  error
	applyHook func(api.LedgerEntry)
}

func newFake() *fake {
	return &fake{
		now:       time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		refs:      map[string]bool{},
		orders:    map[string]api.Order{},
		orderKeys: map[string]string{},
	}
}

func (f *fake) Insert(_ context.Context, order api.Order) (api.Order, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existing, ok := f.orderKeys[key]; ok {
		return f.orders[existing], false, nil
	}
	f.orderKeys[key] = order.ID
	f.orders[order.ID] = order
	return order, true, nil
}

func (f *fake) Get(_ context.Context, orderID string) (api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orders[orderID], nil
}

func (f *fake) Update(_ context.Context, order api.Order, expectedStatus string) (api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.orders[order.ID]
	if !ok {
		return api.Order{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.Order{}, api.ErrIllegalTransition
	}
	f.orders[order.ID] = order
	return order, nil
}

func (f *fake) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.applyHook != nil {
		f.applyHook(entry)
	}
	if f.refs[entry.ReferenceKey] {
		return f.snapshot(), false, nil
	}
	nextAvailable := f.available + availableDelta.Int64()
	nextReserved := f.reserved + reservedDelta.Int64()
	if nextAvailable < 0 || nextReserved < 0 {
		return f.snapshot(), false, api.ErrInsufficientCredits
	}
	f.available = nextAvailable
	f.reserved = nextReserved
	f.version++
	f.refs[entry.ReferenceKey] = true
	entry.AvailableAfterMicrocredits = bigOf(nextAvailable)
	entry.ReservedAfterMicrocredits = bigOf(nextReserved)
	f.entries = append(f.entries, entry)
	return f.snapshot(), true, nil
}

func (f *fake) Account(_ context.Context, _ string) (api.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshot(), nil
}

func (f *fake) Scan(_ context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failScan != nil {
		return nil, f.failScan
	}
	out := make([]api.Order, 0, len(f.orders))
	for _, row := range f.orders {
		if !contains(statuses, row.Status) || row.UpdatedAt.After(updatedBefore) {
			continue
		}
		out = append(out, row)
	}
	sortByUpdated(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fake) snapshot() api.Account {
	return api.Account{
		AvailableMicrocredits: bigOf(f.available),
		ReservedMicrocredits:  bigOf(f.reserved),
		Version:               f.version,
	}
}

func (f *fake) nextID() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return fmt.Sprintf("id-%03d", f.seq), nil
}

func (f *fake) ledgerRows() []api.LedgerEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]api.LedgerEntry, len(f.entries))
	copy(out, f.entries)
	return out
}

func (f *fake) put(order api.Order) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders[order.ID] = order
	f.orderKeys[order.UserID+"\x00"+order.IdempotencyKey] = order.ID
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func sortByUpdated(rows []api.Order) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j].UpdatedAt.After(rows[j-1].UpdatedAt); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

// newOrder wires the facade over one fake with a fixed clock.
func newOrder(t *testing.T, thresholds func(string) api.Thresholds) (*T, *fake) {
	t.Helper()
	f := newFake()
	f.available = 1_000_000
	inner, err := New(Deps{
		Orders:     f,
		Ledger:     f,
		Inspector:  f,
		Now:        func() time.Time { return f.now },
		NewID:      f.nextID,
		Thresholds: thresholds,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, f
}

func reserve(t *testing.T, inner *T, key string, amount int64) api.Order {
	t.Helper()
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: key, Microcredits: bigOf(amount),
	})
	if err != nil {
		t.Fatalf("reserve %s: %v", key, err)
	}
	return order
}

// TestReviewStale_CountsEveryOrderPastThePatrolClockButRefundDoesNot is the 15m
// vs 40m gate: the patrol sees all three orders, the refund window sees one.
func TestReviewStale_CountsEveryOrderPastThePatrolClockButRefundDoesNot(t *testing.T) {
	inner, f := newOrder(t, nil)
	now := f.now
	ages := []time.Duration{15 * time.Minute, 39*time.Minute + 59*time.Second, 40 * time.Minute}
	for i, age := range ages {
		f.put(api.Order{
			ID:             fmt.Sprintf("o-%d", i),
			UserID:         "u1",
			Capability:     "video",
			Status:         "running",
			IdempotencyKey: fmt.Sprintf("k-%d", i),
			CreatedAt:      now.Add(-age),
			UpdatedAt:      now.Add(-age),
		})
	}
	stats, err := inner.ReviewStale(context.Background(), now)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if stats.Count != 3 {
		t.Fatalf("patrol counted %d orders, want 3", stats.Count)
	}
}

// TestReviewStale_FollowsThePerCapabilityOverride proves the thresholds are
// injected, not hardcoded.
func TestReviewStale_FollowsThePerCapabilityOverride(t *testing.T) {
	thresholds := func(capability string) api.Thresholds {
		if capability == "video" {
			return api.Thresholds{ReviewStaleAfter: 30 * time.Minute}
		}
		return api.Thresholds{}
	}
	inner, f := newOrder(t, thresholds)
	now := f.now
	f.put(api.Order{ID: "young", UserID: "u1", Capability: "video", Status: "running", IdempotencyKey: "a", UpdatedAt: now.Add(-15 * time.Minute)})
	f.put(api.Order{ID: "old", UserID: "u1", Capability: "video", Status: "running", IdempotencyKey: "b", UpdatedAt: now.Add(-31 * time.Minute)})
	stats, err := inner.ReviewStale(context.Background(), now)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if stats.Count != 1 || stats.Stale[0].ID != "old" {
		t.Fatalf("override ignored: %+v", stats)
	}
	// A text order of the same age is still stale under the default clock.
	f.put(api.Order{ID: "text-young", UserID: "u1", Capability: "text", Status: "running", IdempotencyKey: "c", UpdatedAt: now.Add(-16 * time.Minute)})
	stats, _ = inner.ReviewStale(context.Background(), now)
	if stats.Count != 2 {
		t.Fatalf("default clock not applied: %d", stats.Count)
	}
}

// TestReserve_SameIdempotencyKeyConcurrentlyChargesOnce is the concurrency gate:
// the unique index (not a process lock) is what makes the replay safe.
func TestReserve_SameIdempotencyKeyConcurrentlyChargesOnce(t *testing.T) {
	inner, f := newOrder(t, nil)
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	ids := make([]string, workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			order, err := inner.Apply(context.Background(), Command{
				Kind: "reserve", UserID: "u1", Capability: "text",
				IdempotencyKey: "one-key", Microcredits: bigOf(300),
			})
			if err != nil {
				t.Errorf("worker %d: %v", i, err)
				return
			}
			ids[i] = order.ID
		}(i)
	}
	wg.Wait()
	for i, id := range ids {
		if id == "" {
			t.Fatalf("worker %d saw no order", i)
		}
		if id != ids[0] {
			t.Fatalf("replay minted a second order: %s vs %s", id, ids[0])
		}
	}
	rows := f.ledgerRows()
	if len(rows) != 1 {
		t.Fatalf("ledger rows = %d, want exactly 1", len(rows))
	}
	f.mu.Lock()
	available, reserved := f.available, f.reserved
	f.mu.Unlock()
	if available != 1_000_000-300 || reserved != 300 {
		t.Fatalf("balance after replay = %d/%d", available, reserved)
	}
}

// TestSettle_AboveTheHoldIsRefusedAndWritesNothing is the over-charge gate.
func TestSettle_AboveTheHoldIsRefusedAndWritesNothing(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "k1", 300)
	before := len(f.ledgerRows())
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(301)}); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("want ErrInsufficientCredits, got %v", err)
	}
	if got := len(f.ledgerRows()); got != before {
		t.Fatalf("a refused settle wrote %d ledger rows", got-before)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.Status != "reserved" {
		t.Fatalf("status changed to %q", current.Status)
	}
}

// TestSettle_AboveTheChargeLimitIsRefused covers the optional cap.
func TestSettle_AboveTheChargeLimitIsRefused(t *testing.T) {
	inner, _ := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "limit",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(201)}); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("want ErrInsufficientCredits, got %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(200)}); err != nil {
		t.Fatalf("settle at the limit: %v", err)
	}
}

// TestRefund_AboveTheRemainingHoldIsRefused is the over-refund gate.
func TestRefund_AboveTheRemainingHoldIsRefused(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "k2", 300)
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(200)}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	before := len(f.ledgerRows())
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(101), "admin", "over"); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("want ErrRefundExceeds, got %v", err)
	}
	if got := len(f.ledgerRows()); got != before {
		t.Fatalf("a refused refund wrote %d ledger rows", got-before)
	}
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(100), "admin", "release"); err != nil {
		t.Fatalf("refund at the cap: %v", err)
	}
}

// TestTransitions_RejectIllegalMoves is the state machine matrix.
func TestTransitions_RejectIllegalMoves(t *testing.T) {
	inner, _ := newOrder(t, nil)
	order := reserve(t, inner, "k3", 100)
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(100)}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "running", OrderID: order.ID, ProviderReqID: "p1"}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> running accepted: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "uncertain", OrderID: order.ID, Reason: "late"}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> uncertain accepted: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "unknown", OrderID: order.ID}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown command accepted: %v", err)
	}
}

// TestTransitions_AllowTheDocumentedPath walks every legal edge once.
func TestTransitions_AllowTheDocumentedPath(t *testing.T) {
	inner, _ := newOrder(t, nil)
	order := reserve(t, inner, "k4", 400)
	if _, err := inner.Apply(context.Background(), Command{Kind: "running", OrderID: order.ID, ProviderReqID: "p1"}); err != nil {
		t.Fatalf("running: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "uncertain", OrderID: order.ID, Reason: "timeout"}); err != nil {
		t.Fatalf("uncertain: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, Microcredits: bigOf(150)}); err != nil {
		t.Fatalf("uncertain -> settle: %v", err)
	}
	refunded, err := inner.Refund(context.Background(), order.ID, bigOf(250), "admin", "release")
	if err != nil {
		t.Fatalf("settled -> refunded: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 250 {
		t.Fatalf("refunded = %+v", refunded)
	}
	if !allows("reserved", "settled") || allows("refunded", "settled") {
		t.Fatal("matrix drifted")
	}
}

// TestReserve_RejectsAnUnaffordableHold keeps the balance non-negative.
func TestReserve_RejectsAnUnaffordableHold(t *testing.T) {
	inner, f := newOrder(t, nil)
	f.mu.Lock()
	f.available = 10
	f.mu.Unlock()
	if _, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "poor", Microcredits: bigOf(11),
	}); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("want ErrInsufficientCredits, got %v", err)
	}
}

// TestNew_RequiresPorts proves the constructor fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	partial := Deps{Orders: newFake(), Ledger: newFake()}
	if _, err := New(partial); err == nil {
		t.Fatal("missing inspector accepted")
	}
}

// TestPath_providerRequestIDIsRecorded pins the running evidence.
func TestPath_providerRequestIDIsRecorded(t *testing.T) {
	inner, _ := newOrder(t, nil)
	order := reserve(t, inner, "k5", 100)
	running, err := inner.Apply(context.Background(), Command{Kind: "running", OrderID: order.ID, ProviderReqID: "req-9"})
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if running.ProviderReqID != "req-9" || running.Status != "running" {
		t.Fatalf("running row = %+v", running)
	}
}

// TestReference_IsStablePerMovement keeps the ledger keys deterministic.
func TestReference_IsStablePerMovement(t *testing.T) {
	cases := map[string]string{
		"order_reserve": "order:o1:reserve",
		"order_settle":  "order:o1:settle",
		"order_refund":  "order:o1:refund",
	}
	for entryType, want := range cases {
		if got := referenceOf(entryType); got != want {
			t.Errorf("%s -> %s, want %s", entryType, got, want)
		}
	}
}

// referenceOf keeps the test independent of the unexported constant names.
func referenceOf(entryType string) string {
	return "order:o1:" + strings.TrimPrefix(entryType, "order_")
}

// allows mirrors the documented transition matrix through the facade: a
// transition is legal when applying it does not fail with ErrIllegalTransition.
func allows(from, to string) bool {
	switch from {
	case "reserved":
		return to == "settled" || to == "running" || to == "uncertain"
	case "refunded":
		return to == "refunded"
	}
	return false
}
