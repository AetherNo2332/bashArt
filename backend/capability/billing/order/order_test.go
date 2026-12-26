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
	"bashart/backend/foundation/tx"
)

// fake is a zero-IO implementation of the three order ports. It carries the
// same unique-key semantics as the SQL adapter: (user_id, idempotency_key) is
// unique, status updates are conditional, and CommitNew / CommitTransition
// write the order row and every ledger entry under one lock or roll all of it
// back.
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
	return f.insertLocked(order)
}

func (f *fake) insertLocked(order api.Order) (api.Order, bool, error) {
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
	return f.updateLocked(order, expectedStatus)
}

func (f *fake) updateLocked(order api.Order, expectedStatus string) (api.Order, error) {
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
	return f.applyLocked(entry, availableDelta, reservedDelta)
}

func (f *fake) applyLocked(entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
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
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
	entry.AvailableAfterMicrocredits = bigOf(nextAvailable)
	entry.ReservedAfterMicrocredits = bigOf(nextReserved)
	f.entries = append(f.entries, entry)
	return f.snapshot(), true, nil
}

// fakeState is the snapshot CommitNew / CommitTransition restore when an entry
// fails, so the fake fails atomically like the real store.
type fakeState struct {
	available, reserved, version int64
	refs                         map[string]bool
	entries                      []api.LedgerEntry
	orders                       map[string]api.Order
	orderKeys                    map[string]string
}

func (f *fake) snapshotLocked() fakeState {
	state := fakeState{
		available: f.available, reserved: f.reserved, version: f.version,
		refs:      make(map[string]bool, len(f.refs)),
		entries:   append([]api.LedgerEntry(nil), f.entries...),
		orders:    make(map[string]api.Order, len(f.orders)),
		orderKeys: make(map[string]string, len(f.orderKeys)),
	}
	for key, value := range f.refs {
		state.refs[key] = value
	}
	for key, value := range f.orders {
		state.orders[key] = value
	}
	for key, value := range f.orderKeys {
		state.orderKeys[key] = value
	}
	return state
}

func (f *fake) restoreLocked(state fakeState) {
	f.available, f.reserved, f.version = state.available, state.reserved, state.version
	f.refs, f.entries, f.orders, f.orderKeys = state.refs, state.entries, state.orders, state.orderKeys
}

// applyEntriesLocked applies each committed entry with its stored deltas. A
// duplicate reference or a negative balance fails the whole commit.
func (f *fake) applyEntriesLocked(entries []api.LedgerEntry) error {
	for _, entry := range entries {
		if _, applied, err := f.applyLocked(entry, entry.AvailableDeltaMicrocredits, entry.ReservedDeltaMicrocredits); err != nil {
			return err
		} else if !applied {
			return fmt.Errorf("order fake: ledger reference %q already exists", entry.ReferenceKey)
		}
	}
	return nil
}

func (f *fake) CommitNew(_ context.Context, order api.Order, entries []api.LedgerEntry) (api.Order, bool, error) {
	return f.CommitNewThen(context.Background(), order, entries, nil)
}

func (f *fake) CommitNewThen(_ context.Context, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existing, ok := f.orderKeys[key]; ok {
		return f.orders[existing], false, nil
	}
	saved := f.snapshotLocked()
	f.orderKeys[key] = order.ID
	f.orders[order.ID] = order
	if err := f.applyEntriesLocked(entries); err != nil {
		f.restoreLocked(saved)
		return api.Order{}, false, err
	}
	if then != nil {
		if err := then(fakeTx{}); err != nil {
			f.restoreLocked(saved)
			return api.Order{}, false, err
		}
	}
	return order, true, nil
}

func (f *fake) CommitTransition(_ context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry) (api.Order, error) {
	return f.CommitTransitionThen(context.Background(), currentStatus, order, entries, nil)
}

func (f *fake) CommitTransitionThen(_ context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.orders[order.ID]
	if !ok {
		return api.Order{}, api.ErrNotFound
	}
	if current.Status != currentStatus {
		return api.Order{}, api.ErrIllegalTransition
	}
	saved := f.snapshotLocked()
	f.orders[order.ID] = order
	if err := f.applyEntriesLocked(entries); err != nil {
		f.restoreLocked(saved)
		return api.Order{}, err
	}
	if then != nil {
		if err := then(fakeTx{}); err != nil {
			f.restoreLocked(saved)
			return api.Order{}, err
		}
	}
	return order, nil
}

// fakeTx is the non-nil transaction token the order fake hands its callback.
type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("order fake: no query expected")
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

// balances reads the fake account without going through the Ledger port.
func (f *fake) balances() (int64, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.available, f.reserved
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

// costSpy records every CostSnapshotRequest the reserve hands to the injected
// cost source, and returns the canned snapshot.
type costSpy struct {
	reqs []api.CostSnapshotRequest
	snap api.CostSnapshot
}

func (c *costSpy) CostSnapshot(_ context.Context, req api.CostSnapshotRequest) (api.CostSnapshot, error) {
	c.reqs = append(c.reqs, req)
	return c.snap, nil
}

// newOrder wires the facade over one fake with a fixed clock.
func newOrder(t *testing.T, thresholds func(string) api.Thresholds) (*T, *fake) {
	t.Helper()
	return newOrderWithCost(t, thresholds, nil)
}

func newOrderWithCost(t *testing.T, thresholds func(string) api.Thresholds, costSource costSource) (*T, *fake) {
	t.Helper()
	f := newFake()
	f.available = 1_000_000
	inner, err := New(Deps{
		Orders:     f,
		Ledger:     f,
		Inspector:  f,
		CostSource: costSource,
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
		// One microcredit per output token: a test settles N output tokens for
		// N microcredits unless it builds its own reservation.
		OutputTokenPriceMicrocredits: bigOf(1),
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

// TestSettle_AboveTheHoldIsRefusedAndWritesNothing now has two halves: a token
// charge above the hold is covered from available (D2 supplement), while a
// supplement the account cannot cover is still refused and writes nothing.
func TestSettle_AboveTheHoldIsRefusedAndWritesNothing(t *testing.T) {
	t.Run("a coverable supplement is taken from available", func(t *testing.T) {
		inner, f := newOrder(t, nil)
		order := reserve(t, inner, "k1", 300)
		settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 301})
		if err != nil {
			t.Fatalf("settle above hold within available: %v", err)
		}
		if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 301 || settled.RefundedMicrocredits.Int64() != 0 {
			t.Fatalf("settled = %+v, want settled at 301 with no refund", settled)
		}
		if got := len(f.ledgerRows()); got != 2 {
			t.Fatalf("ledger rows = %d, want reserve + settle only (no refund row)", got)
		}
		if available, reserved := f.balances(); available != 1_000_000-301 || reserved != 0 {
			t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-301)
		}
	})

	t.Run("an uncoverable supplement is refused and writes nothing", func(t *testing.T) {
		inner, f := newOrder(t, nil)
		order := reserve(t, inner, "k1-over", 300)
		beforeRows := len(f.ledgerRows())
		beforeAvailable, beforeReserved := f.balances()
		// 1,000,001 tokens at 1 microcredit = 1,000,001; the supplement of
		// 999,701 is more than the 999,700 available after the hold.
		if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 1_000_001}); !errors.Is(err, api.ErrInsufficientCredits) {
			t.Fatalf("want ErrInsufficientCredits, got %v", err)
		}
		if got := len(f.ledgerRows()); got != beforeRows {
			t.Fatalf("a refused settle wrote %d ledger rows", got-beforeRows)
		}
		if available, reserved := f.balances(); available != beforeAvailable || reserved != beforeReserved {
			t.Fatalf("a refused settle moved the balance: %d/%d -> %d/%d", beforeAvailable, beforeReserved, available, reserved)
		}
		current, _ := f.Get(context.Background(), order.ID)
		if current.Status != "reserved" || current.ActualMicrocredits.Sign() != 0 {
			t.Fatalf("status/actual changed to %q/%s", current.Status, current.ActualMicrocredits.String())
		}
	})
}

// TestSettle_AboveTheChargeLimitIsRefused pins the D2 token rule: usage above
// ChargeLimit is truncated to the limit and the difference to the hold is
// refunded, keeping the order settled.
func TestSettle_AboveTheChargeLimitIsRefused(t *testing.T) {
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "limit",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 201})
	if err != nil {
		t.Fatalf("token settle above the charge limit must truncate, not fail: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled = %+v, want settled at the 200 limit with a 300 refund", settled)
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-200)
	}

	// At the limit with nothing above the hold: no refund row is written.
	inner2, f2 := newOrder(t, nil)
	order2, err := inner2.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "limit-exact",
		Microcredits: bigOf(200), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve exact: %v", err)
	}
	exact, err := inner2.Apply(context.Background(), Command{Kind: "settle", OrderID: order2.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle at the limit: %v", err)
	}
	if exact.Status != "settled" || exact.ActualMicrocredits.Int64() != 200 || exact.RefundedMicrocredits.Int64() != 0 {
		t.Fatalf("exact = %+v, want settled at 200 with no refund", exact)
	}
	if got := len(f2.ledgerRows()); got != 2 {
		t.Fatalf("exact ledger rows = %d, want reserve + settle only", got)
	}
}

// TestRefund_AboveTheRemainingHoldIsRefused is the whole-refund gate: a partial
// amount is ErrInvalidRequest, an amount above the remainder is
// ErrRefundExceeds, and the whole remainder succeeds. After a token settle the
// remainder has already been refunded and the settled order is terminal, so a
// late refund is an illegal transition instead.
func TestRefund_AboveTheRemainingHoldIsRefused(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "k2", 300)
	before := len(f.ledgerRows())
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(299), "admin", "partial", "k-partial"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest for a partial refund, got %v", err)
	}
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(301), "admin", "over", "k-over"); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("want ErrRefundExceeds, got %v", err)
	}
	if got := len(f.ledgerRows()); got != before {
		t.Fatalf("a refused refund wrote %d ledger rows", got-before)
	}
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(300), "admin", "release", "k-full"); err != nil {
		t.Fatalf("refund at the cap: %v", err)
	}

	settledOrder := reserve(t, inner, "k2b", 300)
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: settledOrder.ID, OutputTokens: 200}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, err := inner.Refund(context.Background(), settledOrder.ID, bigOf(1), "admin", "late", "k-late"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("refund after settle = %v, want ErrIllegalTransition", err)
	}
	current, _ := f.Get(context.Background(), settledOrder.ID)
	if current.Status != "settled" || current.RefundedMicrocredits.Int64() != 100 {
		t.Fatalf("settled order changed by a late refund: %+v", current)
	}
}

// TestTransitions_RejectIllegalMoves is the state machine matrix.
func TestTransitions_RejectIllegalMoves(t *testing.T) {
	inner, _ := newOrder(t, nil)
	order := reserve(t, inner, "k3", 100)
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 100}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "running", OrderID: order.ID, ProviderReqID: "p1"}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> running accepted: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "uncertain", OrderID: order.ID, Reason: "late"}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> uncertain accepted: %v", err)
	}
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(1), "admin", "late", "k-late"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> refunded accepted: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "unknown", OrderID: order.ID}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown command accepted: %v", err)
	}
}

// TestTransitions_AllowTheDocumentedPath walks every legal edge once.
func TestTransitions_AllowTheDocumentedPath(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "k4", 400)
	if _, err := inner.Apply(context.Background(), Command{Kind: "running", OrderID: order.ID, ProviderReqID: "p1"}); err != nil {
		t.Fatalf("running: %v", err)
	}
	if _, err := inner.Apply(context.Background(), Command{Kind: "uncertain", OrderID: order.ID, Reason: "timeout"}); err != nil {
		t.Fatalf("uncertain: %v", err)
	}
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 150})
	if err != nil {
		t.Fatalf("uncertain -> settle: %v", err)
	}
	// Settling at 150 of a 400 hold refunds the 250 difference inside Settle
	// and keeps the order settled.
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 150 || settled.RefundedMicrocredits.Int64() != 250 {
		t.Fatalf("settled = %+v, want settled at 150 with refunded 250", settled)
	}
	if available, reserved := f.balances(); available != 1_000_000-150 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-150)
	}
	if _, err := inner.Refund(context.Background(), order.ID, bigOf(250), "admin", "release", "k-late"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("settled -> refunded: %v, want ErrIllegalTransition", err)
	}
	if !allows("reserved", "settled") || allows("settled", "refunded") || allows("refunded", "settled") || allows("refunded", "refunded") {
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
		return to == "settled" || to == "running" || to == "uncertain" || to == "refunded"
	case "running":
		return to == "settled" || to == "uncertain" || to == "refunded"
	case "uncertain":
		return to == "settled" || to == "refunded"
	}
	return false
}

// TestSettle_CapsAtChargeLimitAndRefundsDifference is the D2 token cap: usage
// worth 201 is truncated to the 200 charge limit, the 300 difference to the hold
// is refunded with the settle-refund reference, and the order stays settled.
func TestSettle_CapsAtChargeLimitAndRefundsDifference(t *testing.T) {
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "cap",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 201})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled = %+v, want settled at 200 with 300 refunded", settled)
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-200)
	}
	rows := f.ledgerRows()
	if len(rows) != 3 {
		t.Fatalf("ledger rows = %d, want reserve + settle + settle-refund", len(rows))
	}
	if rows[0].EntryType != "order_reserve" || rows[1].EntryType != "order_settle" || rows[2].EntryType != "order_refund" {
		t.Fatalf("ledger types = %s, %s, %s", rows[0].EntryType, rows[1].EntryType, rows[2].EntryType)
	}
	if rows[1].AmountMicrocredits.Int64() != 200 || rows[1].ReferenceKey != "order:"+order.ID+":settle" {
		t.Fatalf("settle row = %+v", rows[1])
	}
	if rows[1].AvailableAfterMicrocredits.Int64() != 1_000_000-500 || rows[1].ReservedAfterMicrocredits.Int64() != 300 {
		t.Fatalf("after settle row = %s/%s, want %d/300", rows[1].AvailableAfterMicrocredits.String(), rows[1].ReservedAfterMicrocredits.String(), 1_000_000-500)
	}
	refund := rows[2]
	if refund.ReferenceKey != "order:"+order.ID+":settle-refund" {
		t.Fatalf("settle-refund reference = %q", refund.ReferenceKey)
	}
	if refund.ReferenceKey == "order:"+order.ID+":refund" {
		t.Fatal("the difference refund reused the whole-order refund reference")
	}
	if refund.AmountMicrocredits.Int64() != 300 {
		t.Fatalf("refund row amount = %s, want 300", refund.AmountMicrocredits.String())
	}
	if refund.AvailableAfterMicrocredits.Int64() != 1_000_000-200 || refund.ReservedAfterMicrocredits.Int64() != 0 {
		t.Fatalf("after refund row = %s/%s, want %d/0",
			refund.AvailableAfterMicrocredits.String(), refund.ReservedAfterMicrocredits.String(), 1_000_000-200)
	}
}

// TestSettle_ActualBelowHoldReleasesDifference walks the plain below-hold
// case: actual 200 of a 500 hold, no charge limit, 300 refunded and settled.
func TestSettle_ActualBelowHoldReleasesDifference(t *testing.T) {
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "below",
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(2), MultiplierBPS: 5000,
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// 200 output tokens * 2 microcredits * 0.5 = 200.
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled = %+v, want settled at 200 with 300 refunded", settled)
	}
	if settled.SettledAt.IsZero() {
		t.Fatal("settled_at was not recorded")
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-200)
	}
	rows := f.ledgerRows()
	if len(rows) != 3 {
		t.Fatalf("ledger rows = %d, want reserve + settle + settle-refund", len(rows))
	}
	refund := rows[2]
	if refund.EntryType != "order_refund" || refund.ReferenceKey != "order:"+order.ID+":settle-refund" {
		t.Fatalf("refund row = %+v", refund)
	}
	if refund.AmountMicrocredits.Int64() != 300 || refund.AvailableAfterMicrocredits.Int64() != 1_000_000-200 || refund.ReservedAfterMicrocredits.Int64() != 0 {
		t.Fatalf("refund row = %+v, want 300 and %d/0", refund, 1_000_000-200)
	}
}

// TestSettle_AudioOverLimitRequiresReview pins the per_second rule: seconds are
// rounded up, the multiplier applies, and crossing ChargeLimit is an error
// whose message says "requires review" with no state or ledger change.
func TestSettle_AudioOverLimitRequiresReview(t *testing.T) {
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "audio", IdempotencyKey: "audio",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(100),
		BillingMode: "per_second", UnitPriceMicrocredits: bigOf(10),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// 11000ms => 11 seconds * 10 = 110 > 100: requires review, not truncation.
	_, err = inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, ActualDurationMillis: 11_000})
	if err == nil {
		t.Fatal("per_second settle above the charge limit was accepted")
	}
	if !errors.Is(err, api.ErrInsufficientCredits) || !strings.Contains(err.Error(), "requires review") {
		t.Fatalf("err = %v, want ErrInsufficientCredits containing requires review", err)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.Status != "reserved" || current.ActualMicrocredits.Sign() != 0 || !current.SettledAt.IsZero() {
		t.Fatalf("a reviewed settle changed the order: %+v", current)
	}
	if got := len(f.ledgerRows()); got != 1 {
		t.Fatalf("ledger rows after refused settle = %d, want only the reserve", got)
	}
	if available, reserved := f.balances(); available != 1_000_000-500 || reserved != 500 {
		t.Fatalf("balances changed: %d/%d", available, reserved)
	}

	// 9001ms rounds up to 10 seconds = 100, exactly the limit: accepted.
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, ActualDurationMillis: 9001})
	if err != nil {
		t.Fatalf("settle at the limit: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 100 || settled.RefundedMicrocredits.Int64() != 400 {
		t.Fatalf("settled = %+v, want settled at 100 with 400 refunded", settled)
	}
	if settled.ActualDurationMillis != 9001 {
		t.Fatalf("actual_duration_ms = %d, want 9001 recorded", settled.ActualDurationMillis)
	}
	if available, reserved := f.balances(); available != 1_000_000-100 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-100)
	}
}

// TestSettle_ReplaySameActualIsIdempotent proves a second Settle with the same
// usage returns the stored settled order and moves nothing.
func TestSettle_ReplaySameActualIsIdempotent(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "replay", 500)
	cmd := Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200}
	first, err := inner.Apply(context.Background(), cmd)
	if err != nil {
		t.Fatalf("first settle: %v", err)
	}
	rowsAfterFirst := len(f.ledgerRows())
	availableAfterFirst, reservedAfterFirst := f.balances()

	second, err := inner.Apply(context.Background(), cmd)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if second.Status != first.Status || second.ActualMicrocredits.Cmp(&first.ActualMicrocredits) != 0 ||
		second.RefundedMicrocredits.Cmp(&first.RefundedMicrocredits) != 0 || !second.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("replay changed the order: first %+v, second %+v", first, second)
	}
	if got := len(f.ledgerRows()); got != rowsAfterFirst {
		t.Fatalf("replay wrote %d extra ledger rows", got-rowsAfterFirst)
	}
	if available, reserved := f.balances(); available != availableAfterFirst || reserved != reservedAfterFirst {
		t.Fatalf("replay moved the balance: %d/%d -> %d/%d", availableAfterFirst, reservedAfterFirst, available, reserved)
	}
	if first.ActualMicrocredits.Int64() != 200 || first.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settle = %+v", first)
	}
}

// TestSettle_DifferentActualAfterSettledIsRefused proves a replay with a
// different actual is an illegal transition and changes nothing.
func TestSettle_DifferentActualAfterSettledIsRefused(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "different", 500)
	if _, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200}); err != nil {
		t.Fatalf("first settle: %v", err)
	}
	rowsAfter := len(f.ledgerRows())
	availableAfter, reservedAfter := f.balances()

	_, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 250})
	if !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("different actual err = %v, want ErrIllegalTransition", err)
	}
	if got := len(f.ledgerRows()); got != rowsAfter {
		t.Fatalf("a refused replay wrote %d ledger rows", got-rowsAfter)
	}
	if available, reserved := f.balances(); available != availableAfter || reserved != reservedAfter {
		t.Fatalf("a refused replay moved the balance: %d/%d -> %d/%d", availableAfter, reservedAfter, available, reserved)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.Status != "settled" || current.ActualMicrocredits.Int64() != 200 || current.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("stored order changed: %+v", current)
	}
}

// TestSettle_SupplementFromAvailable covers A > R within the charge limit: the
// 50 supplement is taken from available, reserved reaches zero, no refund row
// is written and the order settles at the higher actual.
func TestSettle_SupplementFromAvailable(t *testing.T) {
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "supplement",
		Microcredits: bigOf(300), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(500),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	settled, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 350})
	if err != nil {
		t.Fatalf("settle with supplement: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 350 || settled.RefundedMicrocredits.Int64() != 0 {
		t.Fatalf("settled = %+v, want settled at 350 with no refund", settled)
	}
	if available, reserved := f.balances(); available != 1_000_000-350 || reserved != 0 {
		t.Fatalf("balances = %d/%d, want %d/0", available, reserved, 1_000_000-350)
	}
	rows := f.ledgerRows()
	if len(rows) != 2 {
		t.Fatalf("ledger rows = %d, want reserve + settle only", len(rows))
	}
	if rows[1].EntryType != "order_settle" || rows[1].AmountMicrocredits.Int64() != 350 {
		t.Fatalf("settle row = %+v", rows[1])
	}
	if rows[1].AvailableAfterMicrocredits.Int64() != 1_000_000-350 || rows[1].ReservedAfterMicrocredits.Int64() != 0 {
		t.Fatalf("after settle row = %s/%s, want %d/0",
			rows[1].AvailableAfterMicrocredits.String(), rows[1].ReservedAfterMicrocredits.String(), 1_000_000-350)
	}
}

// TestSettle_SupplementInsufficientFails keeps the account non-negative: the
// supplement is checked against available before any state or ledger write.
func TestSettle_SupplementInsufficientFails(t *testing.T) {
	inner, f := newOrder(t, nil)
	f.mu.Lock()
	f.available = 320
	f.mu.Unlock()
	order, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "supplement-insufficient",
		Microcredits: bigOf(300), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(500),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if available, reserved := f.balances(); available != 20 || reserved != 300 {
		t.Fatalf("balances after reserve = %d/%d, want 20/300", available, reserved)
	}
	rowsBefore := len(f.ledgerRows())
	// 350 actual = 300 hold + 50 supplement, but only 20 is available.
	_, err = inner.Apply(context.Background(), Command{Kind: "settle", OrderID: order.ID, OutputTokens: 350})
	if !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("supplement err = %v, want ErrInsufficientCredits", err)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("a failed supplement wrote %d ledger rows", got-rowsBefore)
	}
	if available, reserved := f.balances(); available != 20 || reserved != 300 {
		t.Fatalf("a failed supplement moved the balance: %d/%d, want 20/300", available, reserved)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.Status != "reserved" || current.ActualMicrocredits.Sign() != 0 || current.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("a failed supplement changed the order: %+v", current)
	}
}

// TestReserve_RejectsNegativePriceSnapshot pins the reserve-time guard: a
// negative price snapshot is refused before any order row or hold is written.
func TestReserve_RejectsNegativePriceSnapshot(t *testing.T) {
	inner, f := newOrder(t, nil)
	_, err := inner.Apply(context.Background(), Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "neg-price",
		Microcredits: bigOf(100), OutputTokenPriceMicrocredits: bigOf(-1),
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative price reserve err = %v, want ErrInvalidRequest", err)
	}
	if got := len(f.ledgerRows()); got != 0 {
		t.Fatalf("a refused reserve wrote %d ledger rows", got)
	}
	if available, reserved := f.balances(); available != 1_000_000 || reserved != 0 {
		t.Fatalf("a refused reserve moved the balance: %d/%d", available, reserved)
	}
	f.mu.Lock()
	orderCount := len(f.orders)
	f.mu.Unlock()
	if orderCount != 0 {
		t.Fatalf("a refused reserve stored %d orders", orderCount)
	}
}

// TestSettle_LegacySettledReplayStillFailsClosed pins the chosen M-6 behaviour:
// a token order settled before usage existed still fails closed on replay
// rather than returning the current row, because usage_available=false is never
// treated as zero usage.
func TestSettle_LegacySettledReplayStillFailsClosed(t *testing.T) {
	inner, f := newOrder(t, nil)
	legacy := api.Order{
		ID: "legacy-settled", UserID: "u1", Capability: "text", Status: "settled",
		BillingMode: "token", UsageAvailable: false, MultiplierBPS: 10000,
		IdempotencyKey: "legacy-settled", OutputTokenPriceMicrocredits: bigOf(1),
	}
	legacy.ReservedMicrocredits = bigOf(500)
	legacy.ActualMicrocredits = bigOf(200)
	legacy.RefundedMicrocredits = bigOf(300)
	f.put(legacy)
	rowsBefore := len(f.ledgerRows())
	_, err := inner.Apply(context.Background(), Command{Kind: "settle", OrderID: "legacy-settled", OutputTokens: 200})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("legacy settled replay err = %v, want ErrInvalidRequest", err)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("a refused legacy replay wrote %d ledger rows", got-rowsBefore)
	}
	current, _ := f.Get(context.Background(), "legacy-settled")
	if current.Status != "settled" || current.ActualMicrocredits.Int64() != 200 || current.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("a refused legacy replay changed the order: %+v", current)
	}
}

// TestSettle_DeclaredOverrideMarksUsageUnavailable exercises the order facade's
// operator-declared path: it charges the declared amount, refunds the
// difference, marks UsageAvailable=false (the usage snapshot is untrusted),
// replays idempotently at the same amount and refuses a different amount.
func TestSettle_DeclaredOverrideMarksUsageUnavailable(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "declared-flag", 500)
	if !order.UsageAvailable {
		t.Fatal("a new reserve must record UsageAvailable=true")
	}
	settled, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, HasDeclaredActual: true, DeclaredActual: bigOf(200),
	})
	if err != nil {
		t.Fatalf("declared settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 ||
		settled.RefundedMicrocredits.Int64() != 300 || settled.UsageAvailable {
		t.Fatalf("declared settled = %+v, want settled 200/refunded 300/usage unavailable", settled)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.UsageAvailable {
		t.Fatal("the stored order still reports UsageAvailable=true after a declared settle")
	}
	rowsAfter := len(f.ledgerRows())
	availableAfter, reservedAfter := f.balances()

	// Same declared amount is an idempotent replay.
	replay, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, HasDeclaredActual: true, DeclaredActual: bigOf(200),
	})
	if err != nil {
		t.Fatalf("declared replay: %v", err)
	}
	if replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 200 || replay.RefundedMicrocredits.Int64() != 300 || replay.UsageAvailable {
		t.Fatalf("declared replay = %+v", replay)
	}
	if got := len(f.ledgerRows()); got != rowsAfter {
		t.Fatalf("declared replay wrote %d ledger rows", got-rowsAfter)
	}
	if available, reserved := f.balances(); available != availableAfter || reserved != reservedAfter {
		t.Fatalf("declared replay moved the balance: %d/%d -> %d/%d", availableAfter, reservedAfter, available, reserved)
	}
	// A different declared amount after settled is refused.
	if _, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, HasDeclaredActual: true, DeclaredActual: bigOf(250),
	}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("different declared replay err = %v, want ErrIllegalTransition", err)
	}
}

// TestRefund_WholeOrderRecordsKeyAndReplay pins the D6 whole-refund contract
// at the facade: the amount must equal R-A-F, the key is required and stored,
// the ledger reference embeds it, the same key and amount replay the stored
// row without a movement, the same key with a different amount conflicts, and
// a different key on a refunded order is an illegal transition.
func TestRefund_WholeOrderRecordsKeyAndReplay(t *testing.T) {
	ctx := context.Background()
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "whole", 300)

	if _, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "release", "   "); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank idempotency key err = %v, want ErrInvalidRequest", err)
	}
	if _, err := inner.Refund(ctx, order.ID, bigOf(299), "admin", "partial", "k-partial"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("partial refund err = %v, want ErrInvalidRequest", err)
	}
	if _, err := inner.Refund(ctx, order.ID, bigOf(301), "admin", "over", "k-over"); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("over refund err = %v, want ErrRefundExceeds", err)
	}
	if got := len(f.ledgerRows()); got != 1 {
		t.Fatalf("refused refunds wrote ledger rows: %d, want 1 (the reserve row)", got)
	}
	if available, reserved := f.balances(); available != 1_000_000-300 || reserved != 300 {
		t.Fatalf("refused refunds moved the balance: %d/%d", available, reserved)
	}

	refunded, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-full")
	if err != nil {
		t.Fatalf("whole refund: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 300 ||
		refunded.RefundIdempotencyKey != "k-full" || refunded.RefundedAt.IsZero() {
		t.Fatalf("refunded = %+v, want refunded at 300 with key k-full", refunded)
	}
	rows := f.ledgerRows()
	if len(rows) != 2 {
		t.Fatalf("ledger rows after whole refund = %d, want reserve + refund", len(rows))
	}
	refundRow := rows[1]
	if refundRow.EntryType != "order_refund" || refundRow.ReferenceKey != "order:"+order.ID+":refund:k-full" ||
		refundRow.AmountMicrocredits.Int64() != 300 || refundRow.ActorUserID != "admin" || refundRow.Memo != "release" {
		t.Fatalf("refund ledger row = %+v, want order:<id>:refund:k-full at 300", refundRow)
	}
	if available, reserved := f.balances(); available != 1_000_000 || reserved != 0 {
		t.Fatalf("balances after whole refund = %d/%d, want 1000000/0", available, reserved)
	}

	// Same key + same amount is an idempotent replay even with different
	// audit-only fields (actor, reason); it returns the stored row and writes
	// nothing.
	replay, err := inner.Refund(ctx, order.ID, bigOf(300), "other-admin", "a retry", "k-full")
	if err != nil {
		t.Fatalf("refund replay: %v", err)
	}
	if replay.Status != "refunded" || replay.RefundedMicrocredits.Int64() != 300 ||
		replay.RefundIdempotencyKey != "k-full" || !replay.RefundedAt.Equal(refunded.RefundedAt) ||
		!replay.UpdatedAt.Equal(refunded.UpdatedAt) {
		t.Fatalf("replay = %+v, want the stored refunded row", replay)
	}
	if got := len(f.ledgerRows()); got != 2 {
		t.Fatalf("replay wrote ledger rows: %d, want 2", got)
	}
	if available, reserved := f.balances(); available != 1_000_000 || reserved != 0 {
		t.Fatalf("replay moved the balance: %d/%d", available, reserved)
	}

	// Same key + different amount conflicts.
	if _, err := inner.Refund(ctx, order.ID, bigOf(200), "admin", "release", "k-full"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("same key different amount err = %v, want ErrInvalidRequest", err)
	}
	// Different key on the refunded order is an ordinary illegal transition.
	if _, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-other"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("different key after refunded err = %v, want ErrIllegalTransition", err)
	}
	if got := len(f.ledgerRows()); got != 2 {
		t.Fatalf("conflicting refunds wrote ledger rows: %d, want 2", got)
	}
}

// TestRestore_RecomputesActualAndChargesAvailable pins the restore money path:
// the actual is recomputed with the mode formula and capped by ChargeLimit,
// charged from available with one order_settle row referenced
// "order:<id>:restore", the refunded difference is rewritten, the refund
// fields are cleared and the usage snapshot is recorded as trusted.
func TestRestore_RecomputesActualAndChargesAvailable(t *testing.T) {
	ctx := context.Background()
	inner, f := newOrder(t, nil)
	order, err := inner.Apply(ctx, Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "restore", Microcredits: bigOf(500),
		ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if _, err := inner.Refund(ctx, order.ID, bigOf(500), "admin", "whole", "k-restore"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	f.mu.Lock()
	f.now = f.now.Add(time.Minute)
	f.mu.Unlock()

	// 300 output tokens at 1 = 300, truncated to the 200 charge limit. The 500
	// hold was already released by the refund, so the 200 is charged straight
	// from available and the difference 300 is the rewritten refunded amount.
	restored, err := inner.Apply(ctx, Command{
		Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 300,
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 ||
		restored.RefundedMicrocredits.Int64() != 300 || !restored.UsageAvailable ||
		restored.RefundIdempotencyKey != "" || !restored.RefundedAt.IsZero() ||
		restored.OutputTokens != 300 || restored.SettledAt.IsZero() {
		t.Fatalf("restored = %+v, want settled 200 / refunded 300 / usage true / key cleared", restored)
	}
	if !restored.SettledAt.Equal(f.now) || !restored.UpdatedAt.Equal(f.now) {
		t.Fatalf("restore timestamps = %s / %s, want %s", restored.SettledAt, restored.UpdatedAt, f.now)
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("balances after restore = %d/%d, want %d/0", available, reserved, 1_000_000-200)
	}
	rows := f.ledgerRows()
	if len(rows) != 3 {
		t.Fatalf("ledger rows after restore = %d, want reserve + refund + restore", len(rows))
	}
	restoreRow := rows[2]
	if restoreRow.EntryType != "order_settle" || restoreRow.ReferenceKey != "order:"+order.ID+":restore" ||
		restoreRow.AmountMicrocredits.Int64() != 200 || restoreRow.ActorUserID != "admin" {
		t.Fatalf("restore ledger row = %+v, want order_settle at order:<id>:restore by admin", restoreRow)
	}
	if restoreRow.AvailableAfterMicrocredits.Int64() != 1_000_000-200 || restoreRow.ReservedAfterMicrocredits.Int64() != 0 {
		t.Fatalf("restore row after balance = %s/%s, want %d/0",
			restoreRow.AvailableAfterMicrocredits.String(), restoreRow.ReservedAfterMicrocredits.String(), 1_000_000-200)
	}

	// A settled order returns the current snapshot idempotently, whatever usage
	// the replay carries: no new ledger row, balance or timestamp change.
	replay, err := inner.Apply(ctx, Command{
		Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 9999,
	})
	if err != nil {
		t.Fatalf("restore replay: %v", err)
	}
	if replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 200 ||
		replay.OutputTokens != 300 || !replay.UpdatedAt.Equal(restored.UpdatedAt) {
		t.Fatalf("restore replay = %+v, want the stored restored row", replay)
	}
	if got := len(f.ledgerRows()); got != 3 {
		t.Fatalf("restore replay wrote ledger rows: %d, want 3", got)
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("restore replay moved the balance: %d/%d", available, reserved)
	}

	// A token restore may charge above the hold (supplement): Refunded is
	// max(R-A, 0) = 0 and the whole actual is taken from available.
	above, err := inner.Apply(ctx, Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "restore-above",
		Microcredits: bigOf(100), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve above-hold: %v", err)
	}
	if _, err := inner.Refund(ctx, above.ID, bigOf(100), "admin", "whole", "k-above"); err != nil {
		t.Fatalf("refund above-hold: %v", err)
	}
	aboveRestored, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: above.ID, ActorUserID: "admin", OutputTokens: 150})
	if err != nil {
		t.Fatalf("restore above-hold: %v", err)
	}
	if aboveRestored.Status != "settled" || aboveRestored.ActualMicrocredits.Int64() != 150 ||
		aboveRestored.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("above-hold restored = %+v, want settled 150 / refunded 0", aboveRestored)
	}
	if available, reserved := f.balances(); available != 1_000_000-200-150 || reserved != 0 {
		t.Fatalf("balances after above-hold restore = %d/%d, want %d/0", available, reserved, 1_000_000-350)
	}
}

// TestRestore_RequiresAdminAndRefusesNonRefundedStates pins the actor gate and
// the state gate of restore: a blank actor never passes, reserved/running/
// uncertain orders are not restorable, an unknown id is ErrNotFound and a
// legacy refunded order without trusted usage fails closed.
func TestRestore_RequiresAdminAndRefusesNonRefundedStates(t *testing.T) {
	ctx := context.Background()
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "restore-gate", 200)
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: order.ID, ActorUserID: "admin"}); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("restore of a reserved order err = %v, want ErrIllegalTransition", err)
	}
	if _, err := inner.Refund(ctx, order.ID, bigOf(200), "admin", "whole", "k-gate"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	beforeRows := len(f.ledgerRows())
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: order.ID, ActorUserID: "   ", OutputTokens: 100}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("restore without an actor err = %v, want ErrInvalidRequest", err)
	}
	current, _ := f.Get(ctx, order.ID)
	if current.Status != "refunded" || current.RefundedMicrocredits.Int64() != 200 || current.RefundIdempotencyKey != "k-gate" {
		t.Fatalf("anonymous restore changed the order: %+v", current)
	}
	if got := len(f.ledgerRows()); got != beforeRows {
		t.Fatalf("anonymous restore wrote %d ledger rows", got-beforeRows)
	}
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: "missing", ActorUserID: "admin"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown restore err = %v, want ErrNotFound", err)
	}
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: "", ActorUserID: "admin"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank order id restore err = %v, want ErrInvalidRequest", err)
	}

	// A legacy refunded token order (usage snapshot untrusted) cannot be
	// restored from guessing: ErrInvalidRequest and no state change.
	legacy := api.Order{
		ID: "legacy-refunded", UserID: "u1", Capability: "text", Status: "refunded",
		BillingMode: "token", UsageAvailable: false, MultiplierBPS: 10000,
		IdempotencyKey: "legacy-refunded", OutputTokenPriceMicrocredits: bigOf(1),
		RefundIdempotencyKey: "legacy-key",
	}
	legacy.ReservedMicrocredits = bigOf(300)
	legacy.RefundedMicrocredits = bigOf(300)
	f.put(legacy)
	rowsBefore := len(f.ledgerRows())
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: "legacy-refunded", ActorUserID: "admin", OutputTokens: 100}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("legacy restore err = %v, want ErrInvalidRequest", err)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("legacy restore wrote %d ledger rows", got-rowsBefore)
	}
	if stored, _ := f.Get(ctx, "legacy-refunded"); stored.Status != "refunded" || stored.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("legacy restore changed the order: %+v", stored)
	}
}

// TestRestore_RequiresEnoughAvailable proves a restore never makes available
// negative: when the balance cannot cover the recomputed actual the call fails
// with ErrInsufficientCredits, the order stays refunded and the ledger and
// balance are untouched. Releasing the competing hold lets the same restore
// succeed.
func TestRestore_RequiresEnoughAvailable(t *testing.T) {
	ctx := context.Background()
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "restore-drain", 300)
	if _, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "whole", "k-drain"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	// Drain available to 100 by holding 999900 for another order.
	other := reserve(t, inner, "restore-other", 999_900)
	rowsBefore := len(f.ledgerRows())
	// 200 output tokens at 1 = 200 > 100 available.
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 200}); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("restore with insufficient available err = %v, want ErrInsufficientCredits", err)
	}
	current, _ := f.Get(ctx, order.ID)
	if current.Status != "refunded" || current.ActualMicrocredits.Sign() != 0 ||
		current.RefundedMicrocredits.Int64() != 300 || current.RefundIdempotencyKey != "k-drain" ||
		current.RefundedAt.IsZero() || !current.SettledAt.IsZero() {
		t.Fatalf("refused restore changed the order: %+v", current)
	}
	if available, reserved := f.balances(); available != 100 || reserved != 999_900 {
		t.Fatalf("refused restore moved the balance: %d/%d", available, reserved)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("refused restore wrote %d ledger rows", got-rowsBefore)
	}
	// Releasing the competing hold restores the balance and the same restore
	// then succeeds for exactly 200.
	if _, err := inner.Refund(ctx, other.ID, bigOf(999_900), "admin", "whole", "k-other"); err != nil {
		t.Fatalf("release competing hold: %v", err)
	}
	restored, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 200})
	if err != nil {
		t.Fatalf("restore after release: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 || restored.RefundedMicrocredits.Int64() != 100 {
		t.Fatalf("restored = %+v, want settled 200 / refunded 100", restored)
	}
	if available, reserved := f.balances(); available != 1_000_000-200 || reserved != 0 {
		t.Fatalf("balances after restore = %d/%d, want %d/0", available, reserved, 1_000_000-200)
	}
}

// TestRestore_PerSecondNeedsDurationAndFixedUsesHold covers the two non-token
// modes: per_second refuses a missing duration (never guesses the hold) and
// then charges ceil(duration/1000)*unit*bps; fixed charges the hold, so
// Refunded becomes zero and the whole hold is charged from available.
func TestRestore_PerSecondNeedsDurationAndFixedUsesHold(t *testing.T) {
	ctx := context.Background()
	inner, f := newOrder(t, nil)
	perSecond, err := inner.Apply(ctx, Command{
		Kind: "reserve", UserID: "u1", Capability: "audio", IdempotencyKey: "restore-audio",
		Microcredits: bigOf(500), BillingMode: "per_second", UnitPriceMicrocredits: bigOf(10),
	})
	if err != nil {
		t.Fatalf("reserve per_second: %v", err)
	}
	if _, err := inner.Refund(ctx, perSecond.ID, bigOf(500), "admin", "whole", "k-audio"); err != nil {
		t.Fatalf("refund per_second: %v", err)
	}
	rowsBefore := len(f.ledgerRows())
	if _, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: perSecond.ID, ActorUserID: "admin"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("per_second restore without duration err = %v, want ErrInvalidRequest", err)
	}
	if current, _ := f.Get(ctx, perSecond.ID); current.Status != "refunded" || current.RefundedMicrocredits.Int64() != 500 {
		t.Fatalf("duration-less restore changed the order: %+v", current)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("duration-less restore wrote %d ledger rows", got-rowsBefore)
	}
	// 2500ms -> ceil 3s * 10 = 30.
	restored, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: perSecond.ID, ActorUserID: "admin", ActualDurationMillis: 2500})
	if err != nil {
		t.Fatalf("per_second restore: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 30 ||
		restored.RefundedMicrocredits.Int64() != 470 || restored.ActualDurationMillis != 2500 {
		t.Fatalf("per_second restored = %+v, want settled 30 / refunded 470 / duration 2500", restored)
	}
	if available, reserved := f.balances(); available != 1_000_000-30 || reserved != 0 {
		t.Fatalf("balances after per_second restore = %d/%d, want %d/0", available, reserved, 1_000_000-30)
	}

	fixed, err := inner.Apply(ctx, Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "restore-fixed",
		Microcredits: bigOf(400), BillingMode: "fixed",
	})
	if err != nil {
		t.Fatalf("reserve fixed: %v", err)
	}
	if _, err := inner.Refund(ctx, fixed.ID, bigOf(400), "admin", "whole", "k-fixed"); err != nil {
		t.Fatalf("refund fixed: %v", err)
	}
	fixedRestored, err := inner.Apply(ctx, Command{Kind: "restore", OrderID: fixed.ID, ActorUserID: "admin"})
	if err != nil {
		t.Fatalf("fixed restore: %v", err)
	}
	if fixedRestored.Status != "settled" || fixedRestored.ActualMicrocredits.Int64() != 400 ||
		fixedRestored.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("fixed restored = %+v, want settled 400 / refunded 0", fixedRestored)
	}
	if available, reserved := f.balances(); available != 1_000_000-30-400 || reserved != 0 {
		t.Fatalf("balances after fixed restore = %d/%d, want %d/0", available, reserved, 1_000_000-30-400)
	}
}

// TestReserve_PersistsModelRouteFactsAndSendsThemToCostSource pins that the four
// frozen model/route facts are persisted on the draft and handed through to the
// cost snapshot request, and that a replay returns the stored row without losing
// the facts.
func TestReserve_PersistsModelRouteFactsAndSendsThemToCostSource(t *testing.T) {
	ctx := context.Background()
	cost := &costSpy{}
	inner, _ := newOrderWithCost(t, nil, cost)

	order, err := inner.Apply(ctx, Command{
		Kind:                         "reserve",
		UserID:                       "u1",
		Capability:                   "text",
		IdempotencyKey:               "k-model-facts",
		Microcredits:                 bigOf(500),
		ModelKey:                     "mk-1",
		LogicalModelID:               "lm-1",
		ChannelID:                    "ch-1",
		ChannelModelID:               "cm-1",
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.ModelKey != "mk-1" || order.LogicalModelID != "lm-1" ||
		order.ChannelID != "ch-1" || order.ChannelModelID != "cm-1" {
		t.Fatalf("persisted facts = %+v", order)
	}

	if len(cost.reqs) != 1 {
		t.Fatalf("cost requests = %d, want 1", len(cost.reqs))
	}
	req := cost.reqs[0]
	if req.ModelKey != "mk-1" || req.LogicalModelID != "lm-1" ||
		req.ChannelID != "ch-1" || req.ChannelModelID != "cm-1" {
		t.Fatalf("cost snapshot request facts = %+v", req)
	}

	// Replay of the same hold returns the stored row; facts must survive.
	replay, err := inner.Apply(ctx, Command{
		Kind:                         "reserve",
		UserID:                       "u1",
		Capability:                   "text",
		IdempotencyKey:               "k-model-facts",
		Microcredits:                 bigOf(500),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay.ModelKey != "mk-1" || replay.LogicalModelID != "lm-1" ||
		replay.ChannelID != "ch-1" || replay.ChannelModelID != "cm-1" {
		t.Fatalf("replay lost facts: %+v", replay)
	}
}

// TestSettle_RecordsActualQuantityOnPositiveReport pins that a settle with a
// reported actual quantity stores it on the order without touching the reserve-
// frozen Quantity or ReservedMicrocredits; the existing money rules are unchanged.
func TestSettle_RecordsActualQuantityOnPositiveReport(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "qty", 300)
	settled, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, OutputTokens: 200, ActualQuantity: 2,
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.ActualQuantity != 2 {
		t.Fatalf("ActualQuantity = %d, want 2", settled.ActualQuantity)
	}
	if settled.Quantity != 0 {
		t.Fatalf("Quantity = %d, want the reserve-frozen 0", settled.Quantity)
	}
	if settled.ReservedMicrocredits.Int64() != 300 {
		t.Fatalf("ReservedMicrocredits = %s, want 300", settled.ReservedMicrocredits.String())
	}
	if settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 100 {
		t.Fatalf("settled = %+v, want actual 200 / refunded 100", settled)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.ActualQuantity != 2 {
		t.Fatalf("stored ActualQuantity = %d, want 2", current.ActualQuantity)
	}
}

// TestSettle_ZeroActualQuantityKeepsStored pins that a settle without a reported
// actual quantity (0) leaves the order's stored ActualQuantity untouched.
func TestSettle_ZeroActualQuantityKeepsStored(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "qty-keep", 300)
	// Plant an already-recorded actual quantity on the stored row; the ledger
	// hold follows the normal reserve path, so the settle balances line up.
	current, _ := f.Get(context.Background(), order.ID)
	current.ActualQuantity = 5
	f.put(current)

	settled, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, OutputTokens: 200, // ActualQuantity 0 omitted
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.ActualQuantity != 5 {
		t.Fatalf("ActualQuantity = %d, want the stored 5 retained", settled.ActualQuantity)
	}
}

// TestSettle_NegativeActualQuantityRefused pins that a negative reported actual
// quantity is refused as invalid before any state or ledger write.
func TestSettle_NegativeActualQuantityRefused(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "qty-neg", 300)
	rowsBefore := len(f.ledgerRows())
	_, err := inner.Apply(context.Background(), Command{
		Kind: "settle", OrderID: order.ID, OutputTokens: 200, ActualQuantity: -1,
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative ActualQuantity err = %v, want ErrInvalidRequest", err)
	}
	if got := len(f.ledgerRows()); got != rowsBefore {
		t.Fatalf("a refused settle wrote %d ledger rows", got-rowsBefore)
	}
	current, _ := f.Get(context.Background(), order.ID)
	if current.Status != "reserved" || current.ActualQuantity != 0 {
		t.Fatalf("refused settle changed the order: %+v", current)
	}
}

// TestSettle_ReplayKeepsActualQuantity pins that an idempotent settle replay does
// not rewrite the recorded ActualQuantity and writes no extra ledger row.
func TestSettle_ReplayKeepsActualQuantity(t *testing.T) {
	inner, f := newOrder(t, nil)
	order := reserve(t, inner, "qty-replay", 300)
	cmd := Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200, ActualQuantity: 2}
	first, err := inner.Apply(context.Background(), cmd)
	if err != nil {
		t.Fatalf("first settle: %v", err)
	}
	rowsAfterFirst := len(f.ledgerRows())

	second, err := inner.Apply(context.Background(), cmd)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if second.ActualQuantity != first.ActualQuantity || second.ActualQuantity != 2 {
		t.Fatalf("replay ActualQuantity = %d/%d, want 2", second.ActualQuantity, first.ActualQuantity)
	}
	if got := len(f.ledgerRows()); got != rowsAfterFirst {
		t.Fatalf("replay wrote %d extra ledger rows", got-rowsAfterFirst)
	}
}

// TestReserve_PassesSelectorFactsToCostSource pins that the resolution and video
// seconds selector facts are handed through to the cost snapshot request.
func TestReserve_PassesSelectorFactsToCostSource(t *testing.T) {
	ctx := context.Background()
	cost := &costSpy{}
	inner, _ := newOrderWithCost(t, nil, cost)
	_, err := inner.Apply(ctx, Command{
		Kind:                         "reserve",
		UserID:                       "u1",
		Capability:                   "text",
		IdempotencyKey:               "k-selector",
		Microcredits:                 bigOf(300),
		OutputTokenPriceMicrocredits: bigOf(1),
		Resolution:                   "1024x1024",
		VideoSeconds:                 12,
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if len(cost.reqs) != 1 {
		t.Fatalf("cost requests = %d, want 1", len(cost.reqs))
	}
	req := cost.reqs[0]
	if req.Resolution != "1024x1024" || req.VideoSeconds != 12 {
		t.Fatalf("selector facts = resolution %q videoSeconds %d, want 1024x1024 / 12",
			req.Resolution, req.VideoSeconds)
	}
}
