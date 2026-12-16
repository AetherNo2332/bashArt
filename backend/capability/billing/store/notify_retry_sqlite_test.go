package store

// Real-SQLite proof of the durable payment-notification inbox and its retry
// path: the store's four payment_notifications operations, and the real billing
// Module driving HandleNotify -> inbox -> RetryPaymentNotifications over the
// real store. The only test double is the provider gateway, which parses the
// raw callback body stored in the inbox.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing"
	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
)

// notifyRetryGateway is the payment provider double: Open mints deterministic
// provider ids, Parse reconstructs a paid callback from the raw JSON body the
// inbox stored, and a switch makes Parse fail with a retryable upstream error.
type notifyRetryGateway struct {
	mu    sync.Mutex
	fail  error
	calls int
}

func (g *notifyRetryGateway) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	return "prov-" + order.ID, "https://pay.example/" + order.ID, nil
}

func (g *notifyRetryGateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.fail != nil {
		return api.Notification{}, fmt.Errorf("%w #%d", g.fail, g.calls)
	}
	if strings.HasPrefix(notification.Signature, "bad") {
		return api.Notification{}, fmt.Errorf("%w: test signature", api.ErrSignatureInvalid)
	}
	var payload struct {
		ProviderOrderID string `json:"provider_order_id"`
		TradeNo         string `json:"trade_no"`
		PaidCents       int64  `json:"paid_cents"`
		Currency        string `json:"currency"`
	}
	if err := json.Unmarshal(notification.Raw, &payload); err != nil {
		return api.Notification{}, fmt.Errorf("%w: test notification body: %v", api.ErrInvalidRequest, err)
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

func (g *notifyRetryGateway) Settlements(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	return nil, nil
}

func (g *notifyRetryGateway) setFailure(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fail = err
}

func (g *notifyRetryGateway) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

// notifyRetryHarness wires the real billing Module over the real SQLite store,
// a mutable clock and the JSON-parsing gateway. Only the persistence ports are
// the store; the remaining ports stay on contracttest's in-memory doubles.
type notifyRetryHarness struct {
	t       *testing.T
	ctx     context.Context
	db      *sql.DB
	store   *S
	module  *billing.Module
	gateway *notifyRetryGateway
	mu      sync.Mutex
	now     time.Time
	seq     int
}

func newNotifyRetryHarness(t *testing.T) *notifyRetryHarness {
	t.Helper()
	s, db := openSQLite(t)
	h := &notifyRetryHarness{t: t, ctx: context.Background(), db: db, store: s, now: fixedAt, gateway: &notifyRetryGateway{}}
	deps, _ := contracttest.NewDeps()
	deps.Ledger = s
	deps.Orders = s
	deps.Patrol = s
	deps.Shop = s
	deps.Payments = s
	deps.Profiles = s
	deps.Gateway = h.gateway
	deps.Provider = "testpay"
	deps.Now = h.nowFn
	deps.NewID = h.newID
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("new billing module over the real store: %v", err)
	}
	h.module = module
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('p-notify', 'notify credits', 1000, 100, 'CNY', 10, TRUE, ?, ?)`, queryTime(fixedAt), queryTime(fixedAt))
	return h
}

func (h *notifyRetryHarness) nowFn() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

func (h *notifyRetryHarness) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = h.now.Add(d)
}

func (h *notifyRetryHarness) newID() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", h.seq), nil
}

func (h *notifyRetryHarness) createOrder(key string) api.PaymentOrder {
	h.t.Helper()
	order, err := h.module.CreateOrder(h.ctx, "u1", "p-notify", key)
	if err != nil {
		h.t.Fatalf("create order %s: %v", key, err)
	}
	return order
}

// notifyPayload is the raw callback body the gateway parses. The provider order
// id is the only link to the checkout, so the inbox stores it next to the raw
// body and the retried notification can be reconstructed.
func notifyPayload(providerOrderID, tradeNo string, paidCents int64, currency string) []byte {
	return []byte(fmt.Sprintf(`{"provider_order_id":%q,"trade_no":%q,"paid_cents":%d,"currency":%q}`,
		providerOrderID, tradeNo, paidCents, currency))
}

func notifyCallback(order api.PaymentOrder, tradeNo string) api.Notification {
	return api.Notification{
		ProviderOrderID: order.ProviderOrderID,
		Signature:       "good",
		Raw:             notifyPayload(order.ProviderOrderID, tradeNo, order.AmountCents, order.Currency),
	}
}

// notificationRecord is one payment_notifications row read back through SQL.
type notificationRecord struct {
	ID, Provider, ProviderEventID, ProviderOrderID, Signature, RawBody string
	Status, NextAttemptAt, LastError, CreatedAt                        string
	Attempts                                                           int64
}

func readNotificationRecord(t *testing.T, db *sql.DB, provider, eventID string) notificationRecord {
	t.Helper()
	var record notificationRecord
	err := db.QueryRowContext(context.Background(),
		`SELECT id, provider, provider_event_id, provider_order_id, signature, raw_body, status, attempts, next_attempt_at, last_error, created_at
		 FROM payment_notifications WHERE provider = ? AND provider_event_id = ?`, provider, eventID,
	).Scan(&record.ID, &record.Provider, &record.ProviderEventID, &record.ProviderOrderID, &record.Signature,
		&record.RawBody, &record.Status, &record.Attempts, &record.NextAttemptAt, &record.LastError, &record.CreatedAt)
	if err != nil {
		t.Fatalf("read notification row %s/%s: %v", provider, eventID, err)
	}
	return record
}

// TestSQLite_NotificationInboxUpsertAndAttempts proves the four store
// operations: a first failure inserts the retry columns and the provider order
// evidence, a second failure for the same (provider, event id) updates that one
// row in place, a zero next time exhausts it, and attempts round-trip.
func TestSQLite_NotificationInboxUpsertAndAttempts(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-missing"); err != nil || attempts != 0 {
		t.Fatalf("attempts for a missing row = %d, %v; want 0, nil", attempts, err)
	}

	first := api.Notification{
		Provider: "testpay", EventID: "evt-1", ProviderOrderID: "po-1",
		Signature: "sig-1", Raw: []byte(`{"paid":true,"attempt":1}`),
	}
	if err := s.RecordNotificationFailure(ctx, "n-first", first, 1, fixedAt.Add(15*time.Second), "boom-1", fixedAt); err != nil {
		t.Fatalf("record first failure: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM payment_notifications WHERE provider = 'testpay' AND provider_event_id = 'evt-1'`); got != 1 {
		t.Fatalf("rows after first failure = %d, want 1", got)
	}
	row := readNotificationRecord(t, db, "testpay", "evt-1")
	if row.ID != "n-first" || row.Provider != "testpay" || row.ProviderEventID != "evt-1" {
		t.Fatalf("row identity = %+v, want id n-first for testpay/evt-1", row)
	}
	if row.Status != "failed" || row.Attempts != 1 {
		t.Fatalf("row status/attempts = %q/%d, want failed/1", row.Status, row.Attempts)
	}
	if row.NextAttemptAt != queryTime(fixedAt.Add(15*time.Second)) {
		t.Fatalf("next_attempt_at = %q, want %q", row.NextAttemptAt, queryTime(fixedAt.Add(15*time.Second)))
	}
	if row.LastError != "boom-1" || row.ProviderOrderID != "po-1" || row.Signature != "sig-1" || row.RawBody != string(first.Raw) {
		t.Fatalf("first failure evidence = %+v, want last_error/signature/provider_order_id/raw persisted", row)
	}
	if row.CreatedAt != queryTime(fixedAt) {
		t.Fatalf("created_at = %q, want the first attempt time %q", row.CreatedAt, queryTime(fixedAt))
	}
	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-1"); err != nil || attempts != 1 {
		t.Fatalf("attempts after first failure = %d, %v; want 1, nil", attempts, err)
	}

	second := first
	second.Signature = "sig-2"
	second.Raw = []byte(`{"paid":true,"attempt":2}`)
	if err := s.RecordNotificationFailure(ctx, "n-second", second, 2, fixedAt.Add(30*time.Second), "boom-2", fixedAt.Add(15*time.Second)); err != nil {
		t.Fatalf("record second failure: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("rows after the second failure of the same event = %d, want 1 (upsert, no second row)", got)
	}
	row = readNotificationRecord(t, db, "testpay", "evt-1")
	if row.ID != "n-first" {
		t.Fatalf("id after upsert = %q, want the first insert's id n-first", row.ID)
	}
	if row.CreatedAt != queryTime(fixedAt) {
		t.Fatalf("created_at after upsert = %q, want the first insert time %q", row.CreatedAt, queryTime(fixedAt))
	}
	if row.Status != "failed" || row.Attempts != 2 || row.LastError != "boom-2" {
		t.Fatalf("row after upsert = %+v, want failed / attempts 2 / last_error boom-2", row)
	}
	if row.NextAttemptAt != queryTime(fixedAt.Add(30*time.Second)) || row.Signature != "sig-2" || row.RawBody != string(second.Raw) {
		t.Fatalf("row after upsert = %+v, want the updated next/signature/raw", row)
	}

	// A zero next attempt is the exhausted terminal state: the row stays, the
	// attempts stay as history and no next_attempt_at remains.
	if err := s.RecordNotificationFailure(ctx, "n-third", second, 20, time.Time{}, "exhausted", fixedAt.Add(45*time.Second)); err != nil {
		t.Fatalf("record exhausted failure: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("rows after exhaustion = %d, want 1", got)
	}
	row = readNotificationRecord(t, db, "testpay", "evt-1")
	if row.Status != "exhausted" || row.NextAttemptAt != "" || row.LastError != "exhausted" || row.Attempts != 20 {
		t.Fatalf("exhausted row = %+v, want exhausted / empty next / attempts 20", row)
	}
	if attempts, err := s.NotificationAttempts(ctx, "testpay", "evt-1"); err != nil || attempts != 20 {
		t.Fatalf("attempts after exhaustion = %d, %v; want 20, nil", attempts, err)
	}
}

// TestSQLite_DueNotificationsFiltersOrdersAndLimits proves DueNotifications
// returns only failed rows whose next attempt is due, oldest due first, honors
// the limit, and stops returning a row once it is processed or exhausted.
func TestSQLite_DueNotificationsFiltersOrdersAndLimits(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	base := fixedAt
	createdAt := fixedAt.Add(-time.Hour)

	record := func(id, event string, attempts int, nextAt time.Time) {
		t.Helper()
		notification := api.Notification{
			Provider: "testpay", EventID: event, ProviderOrderID: "po-" + event,
			Signature: "sig-" + event, Raw: []byte(`{"event":"` + event + `"}`),
		}
		if err := s.RecordNotificationFailure(ctx, id, notification, attempts, nextAt, "err-"+event, createdAt); err != nil {
			t.Fatalf("record %s: %v", event, err)
		}
	}
	record("n-a", "evt-a", 1, base.Add(-20*time.Second))
	record("n-b", "evt-b", 2, base.Add(-10*time.Second))
	record("n-c", "evt-c", 3, base) // due exactly at now
	record("n-d", "evt-d", 4, base.Add(15*time.Second))
	record("n-processed", "evt-processed", 5, base.Add(-30*time.Second))
	record("n-exhausted", "evt-exhausted", 20, base.Add(-30*time.Second))
	if err := s.MarkNotificationProcessed(ctx, "testpay", "evt-processed"); err != nil {
		t.Fatalf("mark processed: %v", err)
	}
	if err := s.RecordNotificationFailure(ctx, "n-exhausted", api.Notification{
		Provider: "testpay", EventID: "evt-exhausted", ProviderOrderID: "po-evt-exhausted",
	}, 20, time.Time{}, "retry budget spent", base.Add(-20*time.Second)); err != nil {
		t.Fatalf("mark exhausted: %v", err)
	}

	due, err := s.DueNotifications(ctx, base, 10)
	if err != nil {
		t.Fatalf("due notifications: %v", err)
	}
	var events []string
	for _, notification := range due {
		events = append(events, notification.EventID)
	}
	if want := []string{"evt-a", "evt-b", "evt-c"}; !equalStrings(events, want) {
		t.Fatalf("due events = %v, want %v (oldest due first; future/processed/exhausted excluded)", events, want)
	}
	first := due[0]
	if first.Provider != "testpay" || first.ProviderOrderID != "po-evt-a" || first.Signature != "sig-evt-a" ||
		string(first.Raw) != `{"event":"evt-a"}` {
		t.Fatalf("due notification payload = %+v, want the stored provider order, signature and raw body", first)
	}
	if first.Attempts != 1 || !first.NextAttemptAt.Equal(base.Add(-20*time.Second)) || first.LastError != "err-evt-a" {
		t.Fatalf("due notification retry state = attempts %d next %s last_error %q", first.Attempts, first.NextAttemptAt, first.LastError)
	}
	if !first.ReceivedAt.Equal(createdAt) {
		t.Fatalf("due notification received_at = %s, want the first insert time %s", first.ReceivedAt, createdAt)
	}
	if first.Status != "" {
		t.Fatalf("due notification Status = %q, want empty: Status is the provider callback status, not the inbox state", first.Status)
	}

	// The limit is applied after the due filter, oldest first.
	limited, err := s.DueNotifications(ctx, base, 2)
	if err != nil {
		t.Fatalf("due notifications with limit 2: %v", err)
	}
	if len(limited) != 2 || limited[0].EventID != "evt-a" || limited[1].EventID != "evt-b" {
		t.Fatalf("limited due events = %v, want [evt-a evt-b]", dueEvents(limited))
	}

	// Before its next attempt a row is not due: at base-15s only evt-a
	// (next base-20s) is due; evt-b (next base-10s) is still in the future.
	earlier, err := s.DueNotifications(ctx, base.Add(-15*time.Second), 10)
	if err != nil {
		t.Fatalf("due notifications before now: %v", err)
	}
	if want := []string{"evt-a"}; !equalStrings(dueEvents(earlier), want) {
		t.Fatalf("due events at base-15s = %v, want %v", dueEvents(earlier), want)
	}

	// At base+15s the boundary row evt-d joins the due set.
	later, err := s.DueNotifications(ctx, base.Add(15*time.Second), 10)
	if err != nil {
		t.Fatalf("due notifications after now: %v", err)
	}
	if want := []string{"evt-a", "evt-b", "evt-c", "evt-d"}; !equalStrings(dueEvents(later), want) {
		t.Fatalf("due events at base+15s = %v, want %v", dueEvents(later), want)
	}

	// Marking evt-b processed clears its retry state and removes it from the due
	// set while keeping its attempt count as history.
	if err := s.MarkNotificationProcessed(ctx, "testpay", "evt-b"); err != nil {
		t.Fatalf("mark evt-b processed: %v", err)
	}
	processed := readNotificationRecord(t, db, "testpay", "evt-b")
	if processed.Status != "processed" || processed.NextAttemptAt != "" || processed.LastError != "" || processed.Attempts != 2 {
		t.Fatalf("processed row = %+v, want processed / empty next + last_error / attempts 2 kept", processed)
	}
	afterProcess, err := s.DueNotifications(ctx, base, 10)
	if err != nil {
		t.Fatalf("due notifications after processing: %v", err)
	}
	if want := []string{"evt-a", "evt-c"}; !equalStrings(dueEvents(afterProcess), want) {
		t.Fatalf("due events after processing evt-b = %v, want %v", dueEvents(afterProcess), want)
	}
}

// TestSQLite_DueNotificationsUsesParsedTimeAcrossFractionWidths is the
// subsecond regression: stored next_attempt_at values are variable-width
// RFC3339Nano text, so a whole-second row must still be due at a fractional
// now, and a fractional future row must not be due a fraction earlier.
func TestSQLite_DueNotificationsUsesParsedTimeAcrossFractionWidths(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	wholeSecond := time.Date(2026, 12, 14, 12, 0, 15, 0, time.UTC)
	fractional := time.Date(2026, 12, 14, 12, 0, 15, 500_000_000, time.UTC)

	if err := s.RecordNotificationFailure(ctx, "n-whole",
		api.Notification{Provider: "testpay", EventID: "evt-whole", ProviderOrderID: "po-whole"},
		1, wholeSecond, "err", fixedAt); err != nil {
		t.Fatalf("record whole-second row: %v", err)
	}
	if err := s.RecordNotificationFailure(ctx, "n-fraction",
		api.Notification{Provider: "testpay", EventID: "evt-fraction", ProviderOrderID: "po-fraction"},
		1, fractional, "err", fixedAt); err != nil {
		t.Fatalf("record fractional row: %v", err)
	}

	// now = .5s: the whole-second row (text "...15Z") is due, the .5 row is due
	// exactly at now too. A plain text comparison would have dropped evt-whole.
	atFraction, err := s.DueNotifications(ctx, fractional, 10)
	if err != nil {
		t.Fatalf("due at fractional boundary: %v", err)
	}
	if want := []string{"evt-whole", "evt-fraction"}; !equalStrings(dueEvents(atFraction), want) {
		t.Fatalf("due events at .5s = %v, want %v", dueEvents(atFraction), want)
	}
	// now = .25s: the .5s row is not due yet even though its text sorts before
	// the whole-second now text would suggest.
	before, err := s.DueNotifications(ctx, time.Date(2026, 12, 14, 12, 0, 15, 250_000_000, time.UTC), 10)
	if err != nil {
		t.Fatalf("due before fractional row: %v", err)
	}
	if want := []string{"evt-whole"}; !equalStrings(dueEvents(before), want) {
		t.Fatalf("due events at .25s = %v, want %v", dueEvents(before), want)
	}
}

// TestSQLite_HandleNotifyFailureInboxAndRetrySuccess drives the real module and
// store: a retryable failed callback writes the inbox row, the maintenance
// retry replays the stored raw body, the order is paid and credited exactly
// once, and the row is marked processed. A direct success writes no inbox row.
func TestSQLite_HandleNotifyFailureInboxAndRetrySuccess(t *testing.T) {
	h := newNotifyRetryHarness(t)
	ctx := h.ctx
	h.gateway.setFailure(errors.New("provider temporarily unavailable"))
	order := h.createOrder("k-inbox")
	callback := notifyCallback(order, "trade-inbox")

	if _, err := h.module.HandleNotify(ctx, callback); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}
	row := readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID)
	if row.Status != "failed" || row.Attempts != 1 {
		t.Fatalf("inbox row status/attempts = %q/%d, want failed/1", row.Status, row.Attempts)
	}
	nextAt := fixedAt.Add(15 * time.Second)
	if row.NextAttemptAt != queryTime(nextAt) {
		t.Fatalf("next_attempt_at = %q, want %q", row.NextAttemptAt, queryTime(nextAt))
	}
	if row.LastError != "provider temporarily unavailable #1" {
		t.Fatalf("last_error = %q, want the gateway failure text", row.LastError)
	}
	if row.ProviderOrderID != order.ProviderOrderID || row.Signature != "good" || row.RawBody != string(callback.Raw) {
		t.Fatalf("inbox evidence = provider_order_id %q signature %q raw %q", row.ProviderOrderID, row.Signature, row.RawBody)
	}
	if row.CreatedAt != queryTime(fixedAt) {
		t.Fatalf("created_at = %q, want %q", row.CreatedAt, queryTime(fixedAt))
	}
	// The callback named no event id, so the provider order id is the inbox key.
	if row.ProviderEventID != order.ProviderOrderID || row.Provider != "testpay" {
		t.Fatalf("inbox key = %q/%q, want testpay/%q (fallbacks)", row.Provider, row.ProviderEventID, order.ProviderOrderID)
	}
	if status := textValue(t, h.db, `SELECT status FROM payment_orders WHERE id = ?`, order.ID); status != "pending" {
		t.Fatalf("order status after the failed callback = %q, want pending", status)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 0 {
		t.Fatalf("ledger rows after the failed callback = %d, want 0", got)
	}

	// The row is not due before its next attempt; retrying does nothing.
	calls := h.gateway.callCount()
	processed, err := h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32)
	if err != nil || processed != 0 {
		t.Fatalf("retry before due = %d, %v; want 0, nil", processed, err)
	}
	if h.gateway.callCount() != calls {
		t.Fatalf("an early retry called the gateway: calls %d -> %d", calls, h.gateway.callCount())
	}

	// Advance to the due instant and let the gateway recover: the retry pays
	// the order through the real store and marks the inbox row processed.
	h.advance(15 * time.Second)
	h.gateway.setFailure(nil)
	processed, err = h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32)
	if err != nil || processed != 1 {
		t.Fatalf("due retry = %d, %v; want 1, nil", processed, err)
	}
	row = readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID)
	if row.Status != "processed" || row.NextAttemptAt != "" || row.LastError != "" || row.Attempts != 1 {
		t.Fatalf("inbox row after success = %+v, want processed with cleared next/last_error and attempts 1 kept", row)
	}
	if status := textValue(t, h.db, `SELECT status FROM payment_orders WHERE id = ?`, order.ID); status != "paid" {
		t.Fatalf("order status after retry = %q, want paid", status)
	}
	if tradeNo := textValue(t, h.db, `SELECT trade_no FROM payment_orders WHERE id = ?`, order.ID); tradeNo != "trade-inbox" {
		t.Fatalf("order trade_no after retry = %q, want trade-inbox", tradeNo)
	}
	account, err := h.module.Account(ctx, "u1")
	if err != nil || account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("account after retry = %+v, %v; want available 1000 credited once", account, err)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'payment_topup'`, order.ID); got != 1 {
		t.Fatalf("payment_topup rows after retry = %d, want 1", got)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "payment:"+order.ID); got != 1 {
		t.Fatalf("ledger rows for reference payment:%s = %d, want 1", order.ID, got)
	}

	// Replaying the same callback after the paid state is the existing
	// idempotent path: no second credit and no second inbox row.
	if _, err := h.module.HandleNotify(ctx, callback); err != nil {
		t.Fatalf("replayed paid callback: %v", err)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
		t.Fatalf("ledger rows after the replay = %d, want 1", got)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("inbox rows after the replay = %d, want 1", got)
	}
	account, _ = h.module.Account(ctx, "u1")
	if account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("available after the replay = %s, want 1000", account.AvailableMicrocredits.String())
	}
	calls = h.gateway.callCount()
	processed, err = h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32)
	if err != nil || processed != 0 || h.gateway.callCount() != calls {
		t.Fatalf("retry after processed = %d, %v, gateway calls %d -> %d; want 0, nil, no call", processed, err, calls, h.gateway.callCount())
	}

	// A callback that succeeds on first delivery writes no inbox row at all.
	direct := h.createOrder("k-direct-inbox")
	if _, err := h.module.HandleNotify(ctx, notifyCallback(direct, "trade-direct")); err != nil {
		t.Fatalf("direct paid callback: %v", err)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM payment_notifications WHERE provider_event_id = ?`, direct.ProviderOrderID); got != 0 {
		t.Fatalf("inbox rows for a first-delivery success = %d, want 0", got)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM payment_notifications`); got != 1 {
		t.Fatalf("total inbox rows after the direct success = %d, want 1 (only the retried event)", got)
	}
}

// TestSQLite_HandleNotifyNonRetryableFailuresLeaveNoInbox proves the
// classification is fail-closed in the other direction: malformed callbacks,
// bad signatures, unknown orders and a refused amount stay out of the inbox.
func TestSQLite_HandleNotifyNonRetryableFailuresLeaveNoInbox(t *testing.T) {
	h := newNotifyRetryHarness(t)
	ctx := h.ctx
	order := h.createOrder("k-nonretry")
	second := h.createOrder("k-nonretry-2")

	unknown := api.PaymentOrder{ProviderOrderID: "po-unknown", AmountCents: order.AmountCents, Currency: order.Currency}
	cases := []struct {
		name         string
		notification api.Notification
		want         error
	}{
		{
			name:         "missing provider order and event id",
			notification: api.Notification{Signature: "good", Raw: []byte(`{}`)},
			want:         api.ErrInvalidRequest,
		},
		{
			name:         "bad signature",
			notification: api.Notification{ProviderOrderID: order.ProviderOrderID, Signature: "bad", Raw: notifyPayload(order.ProviderOrderID, "trade-bad", order.AmountCents, order.Currency)},
			want:         api.ErrSignatureInvalid,
		},
		{
			name:         "unknown provider order",
			notification: api.Notification{ProviderOrderID: unknown.ProviderOrderID, Signature: "good", Raw: notifyPayload(unknown.ProviderOrderID, "trade-unknown", unknown.AmountCents, unknown.Currency)},
			want:         api.ErrNotFound,
		},
		{
			name:         "paid amount mismatch",
			notification: api.Notification{ProviderOrderID: order.ProviderOrderID, Signature: "good", Raw: notifyPayload(order.ProviderOrderID, "trade-mismatch", order.AmountCents-1, order.Currency)},
			want:         api.ErrInvalidRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := h.module.HandleNotify(ctx, tc.notification); !errors.Is(err, tc.want) {
				t.Fatalf("HandleNotify error = %v, want %v", err, tc.want)
			}
			if got := countRows(t, h.db, `SELECT COUNT(*) FROM payment_notifications`); got != 0 {
				t.Fatalf("inbox rows after a non-retryable refusal = %d, want 0", got)
			}
		})
	}

	// Pay the first order legitimately, then replay its trade number on the
	// second order: the store refuses with ErrInvalidRequest, which is final and
	// must not enter the inbox either.
	if _, err := h.module.HandleNotify(ctx, notifyCallback(order, "trade-shared")); err != nil {
		t.Fatalf("legitimate paid callback: %v", err)
	}
	reused := notifyCallback(second, "trade-shared")
	if _, err := h.module.HandleNotify(ctx, reused); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("reused trade_no error = %v, want ErrInvalidRequest", err)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM payment_notifications`); got != 0 {
		t.Fatalf("inbox rows after refused callbacks = %d, want 0", got)
	}
	if status := textValue(t, h.db, `SELECT status FROM payment_orders WHERE id = ?`, second.ID); status != "pending" {
		t.Fatalf("second order status = %q, want pending", status)
	}
}

// TestSQLite_RetryPaymentNotificationsBacksOffAndExhausts drives the bounded
// retry budget over the real module and store: each failed retry increments
// attempts and moves next_attempt_at forward, the row stays due at its next
// instant, and the twentieth failed attempt retires it as exhausted so no
// further retry calls the gateway.
func TestSQLite_RetryPaymentNotificationsBacksOffAndExhausts(t *testing.T) {
	h := newNotifyRetryHarness(t)
	ctx := h.ctx
	h.gateway.setFailure(errors.New("provider timeout"))
	order := h.createOrder("k-exhaust")
	callback := notifyCallback(order, "trade-exhaust")

	if _, err := h.module.HandleNotify(ctx, callback); err == nil {
		t.Fatal("HandleNotify succeeded while the gateway was failing")
	}
	row := readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID)
	if row.Status != "failed" || row.Attempts != 1 || row.LastError != "provider timeout #1" {
		t.Fatalf("inbox after first failure = %+v, want failed / attempts 1 / last_error #1", row)
	}
	if row.NextAttemptAt != queryTime(fixedAt.Add(15*time.Second)) {
		t.Fatalf("first next_attempt_at = %q, want %q", row.NextAttemptAt, queryTime(fixedAt.Add(15*time.Second)))
	}

	for attempt := 2; attempt <= 20; attempt++ {
		h.advance(15 * time.Second)
		processed, err := h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32)
		if err != nil || processed != 0 {
			t.Fatalf("attempt %d retry = %d, %v; want 0, nil", attempt, processed, err)
		}
		row = readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID)
		if row.Attempts != int64(attempt) {
			t.Fatalf("attempts after retry %d = %d, want %d", attempt, row.Attempts, attempt)
		}
		if want := fmt.Sprintf("provider timeout #%d", attempt); row.LastError != want {
			t.Fatalf("last_error after retry %d = %q, want %q", attempt, row.LastError, want)
		}
		if attempt < 20 {
			if row.Status != "failed" || row.NextAttemptAt != queryTime(h.nowFn().Add(15*time.Second)) {
				t.Fatalf("row after failed retry %d = status %q next %q, want failed and now+15s", attempt, row.Status, row.NextAttemptAt)
			}
		} else if row.Status != "exhausted" || row.NextAttemptAt != "" {
			t.Fatalf("row after failed retry 20 = status %q next %q, want exhausted and no next attempt", row.Status, row.NextAttemptAt)
		}
		if attempt == 2 {
			// The row is due exactly at the new next instant; before it, the
			// retry must not call the gateway or touch the attempts.
			calls := h.gateway.callCount()
			if processed, err := h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32); err != nil || processed != 0 {
				t.Fatalf("retry before the new next_attempt_at = %d, %v; want 0, nil", processed, err)
			}
			if h.gateway.callCount() != calls {
				t.Fatalf("a not-yet-due retry called the gateway: %d -> %d", calls, h.gateway.callCount())
			}
			if again := readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID); again.Attempts != 2 {
				t.Fatalf("attempts after a not-yet-due retry = %d, want 2", again.Attempts)
			}
		}
	}

	if calls := h.gateway.callCount(); calls != 20 {
		t.Fatalf("gateway calls across the bounded retry budget = %d, want 20", calls)
	}
	// Once exhausted the row is not due again, even after the retry interval.
	h.advance(15 * time.Second)
	calls := h.gateway.callCount()
	processed, err := h.module.RetryPaymentNotifications(ctx, h.nowFn(), 32)
	if err != nil || processed != 0 {
		t.Fatalf("retry after exhaustion = %d, %v; want 0, nil", processed, err)
	}
	if h.gateway.callCount() != calls {
		t.Fatalf("an exhausted row called the gateway again: %d -> %d", calls, h.gateway.callCount())
	}
	if due, err := h.store.DueNotifications(ctx, h.nowFn(), 32); err != nil || len(due) != 0 {
		t.Fatalf("due notifications after exhaustion = %d, %v; want none", len(due), err)
	}
	if row := readNotificationRecord(t, h.db, "testpay", order.ProviderOrderID); row.Attempts != 20 || row.Status != "exhausted" {
		t.Fatalf("exhausted row = %+v, want attempts 20 and status exhausted", row)
	}
	if status := textValue(t, h.db, `SELECT status FROM payment_orders WHERE id = ?`, order.ID); status != "pending" {
		t.Fatalf("order status after exhaustion = %q, want pending (no credit from failed retries)", status)
	}
	if got := countRows(t, h.db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 0 {
		t.Fatalf("ledger rows after exhaustion = %d, want 0", got)
	}
}

func dueEvents(notifications []api.Notification) []string {
	out := make([]string, len(notifications))
	for i, notification := range notifications {
		out[i] = notification.EventID
	}
	return out
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
