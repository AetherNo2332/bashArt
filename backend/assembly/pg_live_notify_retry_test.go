//go:build pg_live

package assembly_test

// PostgreSQL live proof of the durable payment-notification retry: migration
// 00014's provider_order_id column, the INSERT / UPDATE-by-key inbox upsert,
// the due query with its time filter and limit, MarkNotificationProcessed, the
// exhausted terminal state, and two same-event writers racing on the first
// insert. The SQLite tests cover the full 20-attempt loop; this file proves the
// same SQL on a real PostgreSQL instance.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
	billingstore "bashart/backend/capability/billing/store"
)

// pgNotifyFixture wires the real billing module over the real PostgreSQL store
// built by newPGGraph. Only the gateway is scripted.
type pgNotifyFixture struct {
	t       *testing.T
	ctx     context.Context
	graph   *adminSurfaceGraph
	store   *billingstore.S
	module  *billing.Module
	gateway *notifyGateway
	clockMu sync.Mutex
	now     time.Time
	idMu    sync.Mutex
	seq     int
}

func newPGNotifyFixture(t *testing.T) *pgNotifyFixture {
	t.Helper()
	g := newPGGraph(t)
	f := &pgNotifyFixture{t: t, ctx: context.Background(), graph: g, now: g.now, gateway: &notifyGateway{fail: errors.New("provider timeout")}}
	store, err := billingstore.New(billingstore.Deps{
		DB: billingstore.WrapSQL(g.db, billingstore.Postgres), Dialect: billingstore.Postgres, Now: f.nowFn,
	})
	if err != nil {
		t.Fatalf("billing store for notification retry: %v", err)
	}
	f.store = store
	deps, _ := contracttest.NewDeps()
	deps.Ledger = store
	deps.Orders = store
	deps.Patrol = store
	deps.Shop = store
	deps.Payments = store
	deps.Profiles = store
	deps.Gateway = f.gateway
	deps.Provider = "testpay"
	deps.Now = f.nowFn
	deps.NewID = f.newID
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("billing module for notification retry: %v", err)
	}
	f.module = module
	if _, err := g.db.ExecContext(f.ctx, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('pg-notify', 'notify credits', 1000, 100, 'CNY', 20, TRUE, $1, $2)`,
		f.nowFn().UTC().Format(time.RFC3339Nano), f.nowFn().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("seed notify product: %v", err)
	}
	return f
}

func (f *pgNotifyFixture) nowFn() time.Time {
	f.clockMu.Lock()
	defer f.clockMu.Unlock()
	return f.now
}

func (f *pgNotifyFixture) advance(d time.Duration) {
	f.clockMu.Lock()
	defer f.clockMu.Unlock()
	f.now = f.now.Add(d)
}

func (f *pgNotifyFixture) newID() (string, error) {
	f.idMu.Lock()
	defer f.idMu.Unlock()
	f.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", f.seq), nil
}

func (f *pgNotifyFixture) createOrder(key string) billingapi.PaymentOrder {
	f.t.Helper()
	order, err := f.module.CreateOrder(f.ctx, f.graph.user.UserID, "pg-notify", key)
	if err != nil {
		f.t.Fatalf("create order %s: %v", key, err)
	}
	return order
}

// TestPG_Live_NotifyRetry exercises the durable inbox on PostgreSQL: a
// retryable failure inserts the row, the retry loop updates it while the
// gateway keeps failing, the due query returns it at the boundary, the
// recovered retry pays the order and marks it processed, and an exhausted row
// is never due again.
func TestPG_Live_NotifyRetry(t *testing.T) {
	ctx := context.Background()
	f := newPGNotifyFixture(t)
	order := f.createOrder("pg-notify-k-1")
	callback := notifyCallback(order, "pg-trade-notify-1")

	if _, err := f.module.HandleNotify(ctx, callback); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}
	var (
		status, nextAttemptAt, lastError, providerOrderID, rawBody, signature string
		attempts                                                              int64
	)
	read := func() {
		t.Helper()
		if err := f.graph.db.QueryRowContext(ctx,
			`SELECT status, attempts, next_attempt_at, last_error, provider_order_id, signature, raw_body
			 FROM payment_notifications WHERE provider = $1 AND provider_event_id = $2`,
			"testpay", order.ProviderOrderID,
		).Scan(&status, &attempts, &nextAttemptAt, &lastError, &providerOrderID, &signature, &rawBody); err != nil {
			t.Fatalf("read notification inbox row: %v", err)
		}
	}
	read()
	if status != "failed" || attempts != 1 || lastError != "provider timeout #1" {
		t.Fatalf("inbox row after first failure = status %q attempts %d last_error %q", status, attempts, lastError)
	}
	if want := f.nowFn().Add(15 * time.Second).UTC().Format(time.RFC3339Nano); nextAttemptAt != want {
		t.Fatalf("next_attempt_at = %q, want %q (migration 00014 column and retry schedule)", nextAttemptAt, want)
	}
	if providerOrderID != order.ProviderOrderID || signature != "good" || rawBody != string(callback.Raw) {
		t.Fatalf("inbox evidence = provider_order_id %q signature %q raw %q", providerOrderID, signature, rawBody)
	}

	// Not due yet: the due query excludes the row and the retry calls nothing.
	due, err := f.store.DueNotifications(ctx, f.nowFn(), 32)
	if err != nil || len(due) != 0 {
		t.Fatalf("DueNotifications at the failure instant = %d, %v; want none", len(due), err)
	}
	if processed, err := f.module.RetryPaymentNotifications(ctx, f.nowFn(), 32); err != nil || processed != 0 {
		t.Fatalf("retry before due = %d, %v; want 0, nil", processed, err)
	}
	due, err = f.store.DueNotifications(ctx, f.nowFn().Add(15*time.Second), 1)
	if err != nil || len(due) != 1 || due[0].EventID != order.ProviderOrderID || due[0].Attempts != 1 {
		t.Fatalf("DueNotifications at the boundary = %+v, %v; want the failed row", due, err)
	}

	// One failed retry: the row is updated in place (same row, no second row),
	// attempts advance and next_attempt_at is pushed to the new now+15s.
	f.advance(15 * time.Second)
	if processed, err := f.module.RetryPaymentNotifications(ctx, f.nowFn(), 32); err != nil || processed != 0 {
		t.Fatalf("failed retry = %d, %v; want 0, nil", processed, err)
	}
	read()
	if status != "failed" || attempts != 2 || lastError != "provider timeout #2" {
		t.Fatalf("inbox row after failed retry = status %q attempts %d last_error %q, want failed/2/#2", status, attempts, lastError)
	}
	if want := f.nowFn().Add(15 * time.Second).UTC().Format(time.RFC3339Nano); nextAttemptAt != want {
		t.Fatalf("next_attempt_at after failed retry = %q, want %q", nextAttemptAt, want)
	}
	var rows int64
	if err := f.graph.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = $1`, order.ProviderOrderID).Scan(&rows); err != nil {
		t.Fatalf("count inbox rows: %v", err)
	}
	if rows != 1 {
		t.Fatalf("inbox rows for the event after retry update = %d, want 1 (upsert by provider + event id)", rows)
	}

	// Recover the gateway at the new due instant: the retry pays the order,
	// credits exactly one top-up entry and marks the row processed.
	f.advance(15 * time.Second)
	f.gateway.setFailure(nil)
	if processed, err := f.module.RetryPaymentNotifications(ctx, f.nowFn(), 32); err != nil || processed != 1 {
		t.Fatalf("recovered retry = %d, %v; want 1, nil", processed, err)
	}
	read()
	if status != "processed" || nextAttemptAt != "" || lastError != "" || attempts != 2 {
		t.Fatalf("inbox row after success = status %q next %q last_error %q attempts %d, want processed / empty / empty / 2", status, nextAttemptAt, lastError, attempts)
	}
	var paidStatus, tradeNo string
	if err := f.graph.db.QueryRowContext(ctx, `SELECT status, trade_no FROM payment_orders WHERE id = $1`, order.ID).Scan(&paidStatus, &tradeNo); err != nil {
		t.Fatalf("read paid order: %v", err)
	}
	if paidStatus != "paid" || tradeNo != "pg-trade-notify-1" {
		t.Fatalf("order after retry = status %q trade_no %q, want paid / pg-trade-notify-1", paidStatus, tradeNo)
	}
	if got := countLedgerRows(t, f, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = $1 AND entry_type = 'payment_topup'`, order.ID); got != 1 {
		t.Fatalf("payment_topup rows after retry = %d, want 1", got)
	}
	account, err := f.module.Account(ctx, f.graph.user.UserID)
	if err != nil || account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("account after retry = %+v, %v; want available 1000", account, err)
	}

	// A replay of the same callback stays idempotent and adds no inbox row.
	if _, err := f.module.HandleNotify(ctx, callback); err != nil {
		t.Fatalf("replayed paid callback: %v", err)
	}
	if got := countLedgerRows(t, f, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
		t.Fatalf("ledger rows after the replay = %d, want 1", got)
	}
	if got := countLedgerRows(t, f, `SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("inbox rows after the replay = %d, want 1", got)
	}

	// An exhausted row (zero next attempt) is inert: not due at the boundary or
	// any later instant, and the retry sweep processes nothing and calls no
	// gateway.
	second := f.createOrder("pg-notify-k-2")
	f.gateway.setFailure(errors.New("provider timeout"))
	if _, err := f.module.HandleNotify(ctx, notifyCallback(second, "pg-trade-notify-2")); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}
	if err := f.store.RecordNotificationFailure(ctx, "pg-exhausted", billingapi.Notification{
		Provider: "testpay", EventID: second.ProviderOrderID, ProviderOrderID: second.ProviderOrderID,
		Signature: "good", Raw: notifyCallbackRaw(second, "pg-trade-notify-2"),
	}, 20, time.Time{}, "retry budget exhausted", f.nowFn()); err != nil {
		t.Fatalf("record exhausted row: %v", err)
	}
	var exStatus, exNext string
	if err := f.graph.db.QueryRowContext(ctx,
		`SELECT status, next_attempt_at FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = $1`,
		second.ProviderOrderID).Scan(&exStatus, &exNext); err != nil {
		t.Fatalf("read exhausted row: %v", err)
	}
	if exStatus != "exhausted" || exNext != "" {
		t.Fatalf("exhausted row = status %q next %q, want exhausted / empty", exStatus, exNext)
	}
	calls := f.gateway.calls()
	f.advance(15 * time.Second)
	if processed, err := f.module.RetryPaymentNotifications(ctx, f.nowFn(), 32); err != nil || processed != 0 {
		t.Fatalf("retry after exhaustion = %d, %v; want 0, nil", processed, err)
	}
	if f.gateway.calls() != calls {
		t.Fatalf("an exhausted row called the gateway: %d -> %d", calls, f.gateway.calls())
	}
	if due, err := f.store.DueNotifications(ctx, f.nowFn(), 32); err != nil || len(due) != 0 {
		t.Fatalf("DueNotifications after exhaustion = %d, %v; want none", len(due), err)
	}
	t.Logf("PG_LIVE_NOTIFY_RETRY_OK order=%s attempts=%d", order.ID, attempts)
}

// TestPG_Live_NotifyRetryConcurrentSameEvent races two failing callbacks for
// the same inbox key on a real PostgreSQL instance: both must end in the one
// row (the unique index arbitrates the first insert and the loser updates it),
// neither caller may surface a store error, and the recovered retry pays the
// order once.
func TestPG_Live_NotifyRetryConcurrentSameEvent(t *testing.T) {
	ctx := context.Background()
	f := newPGNotifyFixture(t)
	order := f.createOrder("pg-notify-concurrent")
	callback := notifyCallback(order, "pg-trade-notify-concurrent")

	start := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := f.module.HandleNotify(ctx, callback)
			errs <- err
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errs; err == nil {
			t.Fatal("HandleNotify succeeded while the gateway was failing")
		} else if errors.Is(err, billingapi.ErrStoreUnavailable) {
			t.Fatalf("concurrent first failure surfaced a store error instead of the gateway error: %v", err)
		}
	}
	var rows int64
	if err := f.graph.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = $1`,
		order.ProviderOrderID).Scan(&rows); err != nil {
		t.Fatalf("count concurrent inbox rows: %v", err)
	}
	if rows != 1 {
		t.Fatalf("inbox rows after two concurrent failures of one event = %d, want 1", rows)
	}
	var attempts int64
	var status, next string
	if err := f.graph.db.QueryRowContext(ctx,
		`SELECT status, attempts, next_attempt_at FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = $1`,
		order.ProviderOrderID).Scan(&status, &attempts, &next); err != nil {
		t.Fatalf("read concurrent inbox row: %v", err)
	}
	if status != "failed" || attempts < 1 || attempts > 2 || next == "" {
		t.Fatalf("concurrent inbox row = status %q attempts %d next %q, want failed with attempts 1..2 and a next attempt", status, attempts, next)
	}

	// The next instant is due (whichever writer's now+15s won is the same
	// clock): recover the gateway and let the retry pay the order once.
	f.advance(15 * time.Second)
	f.gateway.setFailure(nil)
	if processed, err := f.module.RetryPaymentNotifications(ctx, f.nowFn(), 32); err != nil || processed != 1 {
		t.Fatalf("retry after concurrent failures = %d, %v; want 1, nil", processed, err)
	}
	if got := countLedgerRows(t, f, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = $1 AND entry_type = 'payment_topup'`, order.ID); got != 1 {
		t.Fatalf("payment_topup rows after the concurrent event healed = %d, want 1", got)
	}
	if err := f.graph.db.QueryRowContext(ctx,
		`SELECT status FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = $1`,
		order.ProviderOrderID).Scan(&status); err != nil {
		t.Fatalf("read healed inbox row: %v", err)
	}
	if status != "processed" {
		t.Fatalf("inbox status after the retry = %q, want processed", status)
	}
	t.Logf("PG_LIVE_NOTIFY_RETRY_CONCURRENT_OK order=%s attempts=%d", order.ID, attempts)
}

func countLedgerRows(t *testing.T, f *pgNotifyFixture, query string, args ...any) int64 {
	t.Helper()
	var total int64
	if err := f.graph.db.QueryRowContext(f.ctx, query, args...).Scan(&total); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return total
}
