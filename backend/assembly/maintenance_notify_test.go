package assembly_test

// Real-graph maintenance tests for the durable payment-notification retry job:
// a retryable failed callback enters the SQLite inbox, RunOnce drives the
// scheduled job over the real billing module and store, and the bounded
// 15s x 20 retry schedule is exercised through the same module entry point the
// job calls. Only the payment gateway is scripted.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	billingapi "bashart/backend/capability/billing/api"
)

// notifyGateway is the payment provider double for the retry job: it parses a
// paid callback back out of the raw JSON body stored in the inbox and can be
// switched to fail with a retryable upstream error.
type notifyGateway struct {
	scriptedGateway
	parseMu    sync.Mutex
	fail       error
	parseCalls int
}

func (g *notifyGateway) Parse(_ context.Context, notification billingapi.Notification) (billingapi.Notification, error) {
	g.parseMu.Lock()
	defer g.parseMu.Unlock()
	g.parseCalls++
	if g.fail != nil {
		return billingapi.Notification{}, fmt.Errorf("%w #%d", g.fail, g.parseCalls)
	}
	var payload struct {
		ProviderOrderID string `json:"provider_order_id"`
		TradeNo         string `json:"trade_no"`
		PaidCents       int64  `json:"paid_cents"`
		Currency        string `json:"currency"`
	}
	if err := json.Unmarshal(notification.Raw, &payload); err != nil {
		return billingapi.Notification{}, fmt.Errorf("%w: test notification body: %v", billingapi.ErrInvalidRequest, err)
	}
	notification.Provider = "testpay"
	if notification.EventID == "" {
		notification.EventID = "evt-" + payload.ProviderOrderID
	}
	notification.ProviderOrderID = payload.ProviderOrderID
	notification.TradeNo = payload.TradeNo
	notification.PaidCents = payload.PaidCents
	notification.Currency = payload.Currency
	notification.Status = "paid"
	return notification, nil
}

func (g *notifyGateway) setFailure(err error) {
	g.parseMu.Lock()
	defer g.parseMu.Unlock()
	g.fail = err
}

func (g *notifyGateway) calls() int {
	g.parseMu.Lock()
	defer g.parseMu.Unlock()
	return g.parseCalls
}

func notifyCallbackRaw(order billingapi.PaymentOrder, tradeNo string) []byte {
	return []byte(fmt.Sprintf(`{"provider_order_id":%q,"trade_no":%q,"paid_cents":%d,"currency":%q}`,
		order.ProviderOrderID, tradeNo, order.AmountCents, order.Currency))
}

func notifyCallback(order billingapi.PaymentOrder, tradeNo string) billingapi.Notification {
	return billingapi.Notification{
		ProviderOrderID: order.ProviderOrderID,
		Signature:       "good",
		Raw:             notifyCallbackRaw(order, tradeNo),
	}
}

// TestMaintenance_NotifyRetryRuns: a retryable failed callback writes a failed
// due inbox row; after the 15s interval the scheduled billing_notify_retry job
// replays it, pays the order and marks the row processed. The log carries the
// processed counter, and a replay of the same callback still credits once.
func TestMaintenance_NotifyRetryRuns(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	gateway := &notifyGateway{fail: errors.New("provider timeout")}
	module := g.useBillingModule(t, maintenanceBillingOptions{gateway: gateway})
	g.seedTopupProduct("p-notify", 10)
	order, err := module.CreateOrder(ctx, "u1", "p-notify", "k-notify")
	if err != nil {
		t.Fatalf("create topup order: %v", err)
	}
	callback := notifyCallback(order, "trade-notify")
	if _, err := module.HandleNotify(ctx, callback); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}

	if got := g.count(`SELECT COUNT(*) FROM payment_notifications
		WHERE provider = 'testpay' AND provider_event_id = ? AND provider_order_id = ?
		  AND status = 'failed' AND attempts = 1 AND last_error LIKE 'provider timeout%'`,
		order.ProviderOrderID, order.ProviderOrderID); got != 1 {
		t.Fatalf("failed inbox rows after the first callback = %d, want 1 (keyed by the provider order id fallback)", got)
	}
	if next := textValueInTable(t, g.db,
		`SELECT next_attempt_at FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = ?`,
		order.ProviderOrderID); next != g.currentNow().Add(15*time.Second).UTC().Format(time.RFC3339Nano) {
		t.Fatalf("next_attempt_at = %q, want now+15s", next)
	}

	gateway.setFailure(nil)
	g.advance(15 * time.Second)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	g.newRuntime(t, time.UTC).RunOnce(ctx)
	log.SetOutput(previous)

	if !strings.Contains(logs.String(), "job=billing_notify_retry processed=1") {
		t.Fatalf("notify retry job did not report processed=1: %s", logs.String())
	}
	if got := g.count(`SELECT COUNT(*) FROM payment_notifications
		WHERE provider = 'testpay' AND provider_event_id = ? AND status = 'processed'
		  AND attempts = 1 AND next_attempt_at = '' AND last_error = ''`, order.ProviderOrderID); got != 1 {
		t.Fatalf("processed inbox rows after RunOnce = %d, want 1", got)
	}
	if got := g.count(`SELECT COUNT(*) FROM payment_orders WHERE id = ? AND status = 'paid' AND trade_no = 'trade-notify'`, order.ID); got != 1 {
		t.Fatalf("paid order rows after RunOnce = %d, want 1", got)
	}
	account, err := module.Account(ctx, "u1")
	if err != nil || account.AvailableMicrocredits.Int64() != 1000 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after the notify retry = %+v, %v; want available 1000 / reserved 0", account, err)
	}
	if got := g.count(`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'payment_topup'`, order.ID); got != 1 {
		t.Fatalf("payment_topup ledger rows after RunOnce = %d, want 1", got)
	}
	if got := g.count(`SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "payment:"+order.ID); got != 1 {
		t.Fatalf("ledger rows for payment:%s = %d, want 1", order.ID, got)
	}

	// Replaying the same callback after the job healed it stays idempotent: no
	// second ledger row and no new inbox row.
	if _, err := module.HandleNotify(ctx, callback); err != nil {
		t.Fatalf("replayed callback after the retry sweep: %v", err)
	}
	if got := g.count(`SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
		t.Fatalf("ledger rows after the replay = %d, want 1", got)
	}
	if got := g.count(`SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("inbox rows after the replay = %d, want 1", got)
	}
	account, _ = module.Account(ctx, "u1")
	if account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("available after the replay = %s, want 1000", account.AvailableMicrocredits.String())
	}
}

// TestMaintenance_NotifyRetryBackoffAndExhaustion: each failed retry advances
// attempts and the next attempt time; the row stays due at its next instant;
// after the twentieth failed attempt it is exhausted and the scheduled job no
// longer calls the gateway for it.
func TestMaintenance_NotifyRetryBackoffAndExhaustion(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	gateway := &notifyGateway{fail: errors.New("provider timeout")}
	module := g.useBillingModule(t, maintenanceBillingOptions{gateway: gateway})
	g.seedTopupProduct("p-notify", 10)
	order, err := module.CreateOrder(ctx, "u1", "p-notify", "k-notify-exhaust")
	if err != nil {
		t.Fatalf("create topup order: %v", err)
	}
	if _, err := module.HandleNotify(ctx, notifyCallback(order, "trade-exhaust")); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}
	nextAt := func() string {
		return textValueInTable(t, g.db,
			`SELECT next_attempt_at FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = ?`,
			order.ProviderOrderID)
	}
	statusOf := func() string {
		return textValueInTable(t, g.db,
			`SELECT status FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = ?`,
			order.ProviderOrderID)
	}
	attemptsOf := func() int64 {
		return intValueInTable(t, g.db,
			`SELECT attempts FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = ?`,
			order.ProviderOrderID)
	}
	if nextAt() != g.currentNow().Add(15*time.Second).UTC().Format(time.RFC3339Nano) {
		t.Fatalf("first next_attempt_at = %q, want now+15s", nextAt())
	}

	for attempt := 2; attempt <= 20; attempt++ {
		g.advance(15 * time.Second)
		processed, err := module.RetryPaymentNotifications(ctx, g.currentNow(), 32)
		if err != nil || processed != 0 {
			t.Fatalf("retry attempt %d = %d, %v; want 0, nil", attempt, processed, err)
		}
		if got := attemptsOf(); got != int64(attempt) {
			t.Fatalf("attempts after retry %d = %d, want %d", attempt, got, attempt)
		}
		lastErr := textValueInTable(t, g.db,
			`SELECT last_error FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = ?`,
			order.ProviderOrderID)
		if want := fmt.Sprintf("provider timeout #%d", attempt); lastErr != want {
			t.Fatalf("last_error after retry %d = %q, want %q", attempt, lastErr, want)
		}
		if attempt < 20 {
			if statusOf() != "failed" {
				t.Fatalf("status after failed retry %d = %q, want failed", attempt, statusOf())
			}
			if want := g.currentNow().Add(15 * time.Second).UTC().Format(time.RFC3339Nano); nextAt() != want {
				t.Fatalf("next_attempt_at after retry %d = %q, want %q", attempt, nextAt(), want)
			}
			if attempt == 2 {
				// Not due again before the new next instant: no gateway call.
				calls := gateway.calls()
				if processed, err := module.RetryPaymentNotifications(ctx, g.currentNow(), 32); err != nil || processed != 0 {
					t.Fatalf("retry before the new next_attempt_at = %d, %v; want 0, nil", processed, err)
				}
				if gateway.calls() != calls || attemptsOf() != 2 {
					t.Fatalf("a not-yet-due retry changed state: calls %d -> %d, attempts %d", calls, gateway.calls(), attemptsOf())
				}
			}
		} else if statusOf() != "exhausted" || nextAt() != "" {
			t.Fatalf("after the twentieth failure = status %q next %q, want exhausted and no next attempt", statusOf(), nextAt())
		}
	}

	if calls := gateway.calls(); calls != 20 {
		t.Fatalf("gateway calls across the bounded retry budget = %d, want 20", calls)
	}

	// The scheduled job runs once more after the retry interval: the exhausted
	// row is not due, so the gateway is not called and the counter stays zero.
	g.advance(15 * time.Second)
	calls := gateway.calls()
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	g.newRuntime(t, time.UTC).RunOnce(ctx)
	log.SetOutput(previous)
	if gateway.calls() != calls {
		t.Fatalf("an exhausted row called the gateway from the job: %d -> %d", calls, gateway.calls())
	}
	if !strings.Contains(logs.String(), "job=billing_notify_retry processed=0") {
		t.Fatalf("notify retry job did not report processed=0 after exhaustion: %s", logs.String())
	}
	if attemptsOf() != 20 || statusOf() != "exhausted" || nextAt() != "" {
		t.Fatalf("exhausted row after the job = attempts %d status %q next %q, want 20/exhausted/empty", attemptsOf(), statusOf(), nextAt())
	}
	if got := g.count(`SELECT COUNT(*) FROM credit_ledger_entries`); got != 0 {
		t.Fatalf("ledger rows after exhaustion = %d, want 0", got)
	}
}
