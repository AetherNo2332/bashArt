package order

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

func newTestOrderFacade(t *testing.T, f *fake) *T {
	t.Helper()
	facade, err := New(Deps{
		Orders:    f,
		Ledger:    f,
		Inspector: f,
		Now:       func() time.Time { return f.now },
		NewID: func() (string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.seq++
			return string(rune('a'+(f.seq-1)%26)) + "-" + time.Duration(f.seq).String(), nil
		},
	})
	if err != nil {
		t.Fatalf("new order facade: %v", err)
	}
	return facade
}

func TestPrepareRetryValidationAndMissingOrder(t *testing.T) {
	f := newFake()
	facade := newTestOrderFacade(t, f)
	ctx := context.Background()

	if _, err := facade.PrepareRetry(ctx, api.PrepareRetryRequest{OrderID: "", IdempotencyKey: "k"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank order id err = %v, want ErrInvalidRequest", err)
	}
	if _, err := facade.PrepareRetry(ctx, api.PrepareRetryRequest{OrderID: "o1", IdempotencyKey: "  "}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank idempotency key err = %v, want ErrInvalidRequest", err)
	}
	if _, err := facade.PrepareRetry(ctx, api.PrepareRetryRequest{OrderID: "missing", IdempotencyKey: "k"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing order err = %v, want ErrNotFound", err)
	}
}

func TestPrepareRetryAllowedStatesAndRollback(t *testing.T) {
	f := newFake()
	f.available = 1_000
	facade := newTestOrderFacade(t, f)
	ctx := context.Background()

	reserved, err := facade.Apply(ctx, Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "rk-1",
		Microcredits: bigOf(300), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	entriesBefore := len(f.entries)
	explicitNow := f.now.Add(5 * time.Minute)
	calls := 0
	got, err := facade.PrepareRetry(ctx, api.PrepareRetryRequest{
		OrderID: reserved.ID, IdempotencyKey: "retry-1", Now: explicitNow,
		Then: func(tx.Tx) error { calls++; return nil },
	})
	if err != nil {
		t.Fatalf("prepare retry reserved: %v", err)
	}
	if calls != 1 || got.Status != "reserved" || !got.UpdatedAt.Equal(explicitNow) {
		t.Fatalf("reserved retry got=%+v calls=%d, want reserved at %v / 1 call", got, calls, explicitNow)
	}
	if len(f.entries) != entriesBefore || f.available != 700 || f.reserved != 300 {
		t.Fatalf("ledger moved during reserved retry: entries=%d avail=%d res=%d", len(f.entries), f.available, f.reserved)
	}

	// Move to running, then re-arm with zero Now (uses injected clock) and verify rollback on Then error.
	running, err := facade.Apply(ctx, Command{Kind: "running", OrderID: reserved.ID, ProviderReqID: "prov-1"})
	if err != nil {
		t.Fatalf("mark running: %v", err)
	}
	f.now = explicitNow.Add(3 * time.Minute)
	failNow := f.now.Add(2 * time.Minute)
	_, err = facade.PrepareRetry(ctx, api.PrepareRetryRequest{
		OrderID: running.ID, IdempotencyKey: "retry-fail", Now: failNow,
		Then: func(tx.Tx) error { return errors.New("boom") },
	})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("failed Then err = %v, want ErrStoreUnavailable", err)
	}
	afterFail := f.orders[running.ID]
	if !afterFail.UpdatedAt.Equal(running.UpdatedAt) {
		t.Fatalf("UpdatedAt mutated despite rollback: got %v, want %v", afterFail.UpdatedAt, running.UpdatedAt)
	}

	got, err = facade.PrepareRetry(ctx, api.PrepareRetryRequest{
		OrderID: running.ID, IdempotencyKey: "retry-2",
		Then: func(tx.Tx) error { calls++; return nil },
	})
	if err != nil {
		t.Fatalf("prepare retry running: %v", err)
	}
	if calls != 2 || got.Status != "running" || got.ProviderReqID != "prov-1" || !got.UpdatedAt.Equal(f.now) {
		t.Fatalf("running retry got=%+v calls=%d", got, calls)
	}
	if len(f.entries) != entriesBefore || f.available != 700 || f.reserved != 300 {
		t.Fatalf("ledger moved during running retry: entries=%d avail=%d res=%d", len(f.entries), f.available, f.reserved)
	}
}

func TestPrepareRetryRefusesTerminalAndUncertainStates(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, facade *T, f *fake) api.Order
	}{
		{
			name: "settled",
			setup: func(t *testing.T, facade *T, _ *fake) api.Order {
				o, err := facade.Apply(context.Background(), Command{
					Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "k-settled",
					Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
				})
				if err != nil {
					t.Fatalf("reserve: %v", err)
				}
				o, err = facade.Apply(context.Background(), Command{Kind: "settle", OrderID: o.ID, OutputTokens: 100})
				if err != nil {
					t.Fatalf("settle: %v", err)
				}
				return o
			},
		},
		{
			name: "uncertain",
			setup: func(t *testing.T, facade *T, _ *fake) api.Order {
				o, err := facade.Apply(context.Background(), Command{
					Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "k-uncertain",
					Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
				})
				if err != nil {
					t.Fatalf("reserve: %v", err)
				}
				o, err = facade.Apply(context.Background(), Command{Kind: "uncertain", OrderID: o.ID, Reason: "timeout"})
				if err != nil {
					t.Fatalf("uncertain: %v", err)
				}
				return o
			},
		},
		{
			name: "refunded",
			setup: func(t *testing.T, facade *T, _ *fake) api.Order {
				o, err := facade.Apply(context.Background(), Command{
					Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "k-refunded",
					Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
				})
				if err != nil {
					t.Fatalf("reserve: %v", err)
				}
				o, err = facade.Refund(context.Background(), o.ID, bigOf(200), "admin-1", "fail", "ref-k")
				if err != nil {
					t.Fatalf("refund: %v", err)
				}
				return o
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.available = 1_000
			facade := newTestOrderFacade(t, f)
			ord := tc.setup(t, facade, f)
			calls := 0
			_, err := facade.PrepareRetry(context.Background(), api.PrepareRetryRequest{
				OrderID: ord.ID, IdempotencyKey: "retry-refused",
				Then: func(tx.Tx) error { calls++; return nil },
			})
			if !errors.Is(err, api.ErrRetryNotAllowed) {
				t.Fatalf("err = %v, want ErrRetryNotAllowed", err)
			}
			if calls != 0 {
				t.Fatalf("Then called %d times on %s order, want 0", calls, tc.name)
			}
		})
	}
}

type racyOrders struct {
	*fake
	hookOnce bool
	onCommit func()
}

func (r *racyOrders) CommitTransitionThen(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error) {
	if !r.hookOnce && r.onCommit != nil {
		r.hookOnce = true
		r.onCommit()
	}
	return r.fake.CommitTransitionThen(ctx, currentStatus, order, entries, then)
}

func TestPrepareRetryHandlesConcurrentStatusChange(t *testing.T) {
	ctx := context.Background()

	// Concurrent reserved -> running retries once and succeeds.
	t.Run("reserved_to_running", func(t *testing.T) {
		f := newFake()
		f.available = 1_000
		racy := &racyOrders{fake: f}
		facade, err := New(Deps{
			Orders: racy, Ledger: f, Inspector: f,
			Now:   func() time.Time { return f.now },
			NewID: func() (string, error) { f.seq++; return "id-" + time.Duration(f.seq).String(), nil },
		})
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		ord, err := facade.Apply(ctx, Command{
			Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "k-race-run",
			Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		racy.onCommit = func() {
			row := f.orders[ord.ID]
			row.Status = "running"
			row.ProviderReqID = "prov-race"
			f.orders[ord.ID] = row
		}
		calls := 0
		got, err := facade.PrepareRetry(ctx, api.PrepareRetryRequest{
			OrderID: ord.ID, IdempotencyKey: "retry-race",
			Then: func(tx.Tx) error { calls++; return nil },
		})
		if err != nil {
			t.Fatalf("PrepareRetry race reserved->running: %v", err)
		}
		if got.Status != "running" || got.ProviderReqID != "prov-race" || calls != 1 {
			t.Fatalf("got=%+v calls=%d, want running / prov-race / 1", got, calls)
		}
	})

	// Concurrent reserved -> refunded returns ErrRetryNotAllowed without running Then.
	t.Run("reserved_to_refunded", func(t *testing.T) {
		f := newFake()
		f.available = 1_000
		racy := &racyOrders{fake: f}
		facade, err := New(Deps{
			Orders: racy, Ledger: f, Inspector: f,
			Now:   func() time.Time { return f.now },
			NewID: func() (string, error) { f.seq++; return "id-" + time.Duration(f.seq).String(), nil },
		})
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		ord, err := facade.Apply(ctx, Command{
			Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "k-race-ref",
			Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		racy.onCommit = func() {
			row := f.orders[ord.ID]
			row.Status = "refunded"
			f.orders[ord.ID] = row
		}
		calls := 0
		_, err = facade.PrepareRetry(ctx, api.PrepareRetryRequest{
			OrderID: ord.ID, IdempotencyKey: "retry-race-ref",
			Then: func(tx.Tx) error { calls++; return nil },
		})
		if !errors.Is(err, api.ErrRetryNotAllowed) || calls != 0 {
			t.Fatalf("err=%v calls=%d, want ErrRetryNotAllowed / 0", err, calls)
		}
	})
}
