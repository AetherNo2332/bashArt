// Package contracttest runs the billing contract against any implementation. It
// depends only on api/ plus a zero-IO in-memory implementation of every port, so
// a consumer proves two things at once: the contract is implementable without a
// database handle, and the five documented invariants hold.
//
// Run is generic so the consumer can pass its own constructor directly
// (contracttest.Run(t, billing.New)) without naming api.Deps in its test file:
// ports declared in api/deps.go may only be referenced by assembly/, module.go
// and api/** (guard G3).
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

const incomeSeven = "redeem|admin_grant|admin_adjustment|signup_bonus|checkin_bonus|payment_topup|referral_commission"

// memory is a zero-IO implementation of every billing port. The fact that it
// fits in one file is the evidence that api/ exposes ports, not a repository.
type memory struct {
	mu       sync.Mutex
	now      time.Time
	seq      int
	accounts map[string]*accountRow
	refs     map[string]string
	entries  map[string][]api.LedgerEntry
	orders   map[string]api.Order
	orderKey map[string]string
	products map[string]api.Product
	batches  map[string]api.RedeemBatch
	codes    map[string]codeRow
	payments map[string]api.PaymentOrder
	payKey   map[string]string
	backoff  map[string]time.Time
	profiles map[string]profileRow
	bindings map[string]string
	commits  map[string]api.CommissionRequest
	runs     []api.ReconcileReport
	facts    map[string]api.Incident
	settle   []api.PaymentOrder
}

type accountRow struct {
	available int64
	reserved  int64
	version   int64
}

type codeRow struct {
	batchID  string
	amount   int64
	redeemed string
	at       time.Time
}

type profileRow struct {
	userID string
	bps    int64
}

// newMemory seeds one fake with a fixed clock and a deterministic id source.
func newMemory() *memory {
	return &memory{
		now:      time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		accounts: map[string]*accountRow{},
		refs:     map[string]string{},
		entries:  map[string][]api.LedgerEntry{},
		orders:   map[string]api.Order{},
		orderKey: map[string]string{},
		products: map[string]api.Product{},
		batches:  map[string]api.RedeemBatch{},
		codes:    map[string]codeRow{},
		payments: map[string]api.PaymentOrder{},
		payKey:   map[string]string{},
		backoff:  map[string]time.Time{},
		profiles: map[string]profileRow{},
		bindings: map[string]string{},
		commits:  map[string]api.CommissionRequest{},
		facts:    map[string]api.Incident{},
	}
}

func (m *memory) deps() api.Deps {
	return api.Deps{
		Ledger:     m,
		Orders:     m,
		Patrol:     m,
		Backoff:    m,
		Shop:       m,
		Payments:   m,
		Gateway:    m,
		Profiles:   m,
		Now:        func() time.Time { return m.now },
		NewID:      m.newID,
		Thresholds: func(string) api.Thresholds { return api.Thresholds{} },
		Facts:      func(_ context.Context, ids []string) ([]api.Incident, error) { return m.incidents(ids), nil },
		Provider:   "contract",
	}
}

func (m *memory) newID() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	return fmt.Sprintf("%032x", m.seq), nil
}

func (m *memory) incidents(ids []string) []api.Incident {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Incident, 0, len(ids))
	for _, id := range ids {
		if incident, ok := m.facts[id]; ok {
			out = append(out, incident)
		}
	}
	return out
}

func (m *memory) account(userID string) *accountRow {
	row, ok := m.accounts[userID]
	if !ok {
		row = &accountRow{}
		m.accounts[userID] = row
	}
	return row
}

// ---- api.Ledger ----

func (m *memory) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.account(entry.UserID)
	if _, duplicate := m.refs[entry.ReferenceKey]; duplicate {
		return m.snapshot(entry.UserID), false, nil
	}
	nextAvailable := row.available + availableDelta.Int64()
	nextReserved := row.reserved + reservedDelta.Int64()
	if nextAvailable < 0 || nextReserved < 0 {
		return m.snapshot(entry.UserID), false, api.ErrInsufficientCredits
	}
	row.available = nextAvailable
	row.reserved = nextReserved
	row.version++
	m.refs[entry.ReferenceKey] = entry.ID
	entry.AvailableAfterMicrocredits = bigOf(nextAvailable)
	entry.ReservedAfterMicrocredits = bigOf(nextReserved)
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = m.now
	}
	m.entries[entry.UserID] = append(m.entries[entry.UserID], entry)
	return m.snapshot(entry.UserID), true, nil
}

func (m *memory) Account(_ context.Context, userID string) (api.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot(userID), nil
}

func (m *memory) Entries(_ context.Context, userID string, entryTypes []string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := m.entries[userID]
	filtered := make([]api.LedgerEntry, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		if len(entryTypes) > 0 && !contains(entryTypes, rows[i].EntryType) {
			continue
		}
		filtered = append(filtered, rows[i])
	}
	total := int64(len(filtered))
	if offset > len(filtered) {
		return nil, total, nil
	}
	filtered = filtered[offset:]
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, total, nil
}

func (m *memory) snapshot(userID string) api.Account {
	row := m.account(userID)
	return api.Account{
		UserID:                userID,
		AvailableMicrocredits: bigOf(row.available),
		ReservedMicrocredits:  bigOf(row.reserved),
		Version:               row.version,
	}
}

// ---- api.Orders ----

func (m *memory) Insert(_ context.Context, order api.Order) (api.Order, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existingID, ok := m.orderKey[key]; ok {
		return m.orders[existingID], false, nil
	}
	m.orderKey[key] = order.ID
	m.orders[order.ID] = order
	return order, true, nil
}

func (m *memory) Get(_ context.Context, orderID string) (api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.orders[orderID], nil
}

func (m *memory) Update(_ context.Context, order api.Order, expectedStatus string) (api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.orders[order.ID]
	if !ok {
		return api.Order{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.Order{}, api.ErrIllegalTransition
	}
	m.orders[order.ID] = order
	return order, nil
}

// ---- api.Patrol ----

func (m *memory) Scan(_ context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Order, 0, len(m.orders))
	for _, order := range m.orders {
		if !contains(statuses, order.Status) {
			continue
		}
		if order.UpdatedAt.After(updatedBefore) {
			continue
		}
		out = append(out, order)
	}
	sortOrders(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memory) ActivePayments(_ context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var total int64
	for _, order := range m.payments {
		if order.UserID == userID && order.Status == "pending" {
			total++
		}
	}
	return total, nil
}

func (m *memory) RecordReconciliation(_ context.Context, report api.ReconcileReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs = append(m.runs, report)
	return nil
}

// ---- api.Backoff ----

func (m *memory) Load(_ context.Context, key string) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	until, ok := m.backoff[key]
	return until, ok, nil
}

func (m *memory) Store(_ context.Context, key string, until time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.backoff[key] = until
	return nil
}

func (m *memory) Clear(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.backoff, key)
	return nil
}

// ---- api.Shop ----

func (m *memory) PublishBatch(_ context.Context, batch api.RedeemBatch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, code := range batch.Codes {
		if _, exists := m.codes[code]; exists {
			return api.ErrInvalidRequest
		}
		m.codes[code] = codeRow{batchID: batch.ID, amount: batch.Microcredits.Int64()}
	}
	m.batches[batch.ID] = batch
	return nil
}

func (m *memory) ClaimCode(_ context.Context, code, userID string, at time.Time) (big.Int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.codes[code]
	if !ok {
		return big.Int{}, api.ErrNotFound
	}
	if row.redeemed != "" {
		return big.Int{}, api.ErrInvalidRequest
	}
	row.redeemed = userID
	row.at = at
	m.codes[code] = row
	return bigOf(row.amount), nil
}

func (m *memory) Product(_ context.Context, productID string) (api.Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.products[productID], nil
}

// ---- api.Payments ----

func (m *memory) Create(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existingID, ok := m.payKey[key]; ok {
		return m.payments[existingID], false, nil
	}
	product, ok := m.products[order.ProductID]
	if !ok {
		return api.PaymentOrder{}, false, api.ErrNotFound
	}
	if product.Stock <= 0 {
		return api.PaymentOrder{}, false, api.ErrLimitExceeded
	}
	product.Stock--
	m.products[order.ProductID] = product
	order.StockReserved = true
	m.payKey[key] = order.ID
	m.payments[order.ID] = order
	return order, true, nil
}

func (m *memory) Find(_ context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, order := range m.payments {
		if order.Provider == provider && order.ProviderOrderID == providerOrderID {
			return order, nil
		}
	}
	return api.PaymentOrder{}, nil
}

func (m *memory) Advance(_ context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.payments[order.ID]
	if !ok {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if current.StockReserved && !order.StockReserved {
		product := m.products[current.ProductID]
		product.Stock++
		m.products[current.ProductID] = product
	}
	m.payments[order.ID] = order
	return order, nil
}

// ---- api.Gateway ----

func (m *memory) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	return "provider-" + order.ID, "https://pay.example/" + order.ID, nil
}

func (m *memory) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	if strings.HasPrefix(notification.Signature, "bad") {
		return api.Notification{}, api.ErrSignatureInvalid
	}
	notification.Provider = "contract"
	notification.EventID = "event-" + notification.ProviderOrderID
	notification.Status = "paid"
	if strings.Contains(string(notification.Raw), "close") {
		notification.Status = "closed"
	}
	return notification, nil
}

func (m *memory) Settlements(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.PaymentOrder, len(m.settle))
	copy(out, m.settle)
	return out, nil
}

// ---- api.Profiles ----

func (m *memory) Lookup(_ context.Context, code string) (string, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.profiles[code]
	if !ok {
		return "", 0, nil
	}
	return row.userID, row.bps, nil
}

func (m *memory) Bind(_ context.Context, code, referredUserID string, _ time.Time) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.profiles[code]
	if !ok {
		return "", false, nil
	}
	if _, bound := m.bindings[referredUserID]; bound {
		return row.userID, false, nil
	}
	m.bindings[referredUserID] = row.userID
	return row.userID, true, nil
}

func (m *memory) Record(_ context.Context, commission api.CommissionRequest) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.commits[commission.ReferenceKey]; exists {
		return false, nil
	}
	m.commits[commission.ReferenceKey] = commission
	return true, nil
}

// ---- helpers ----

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

func sortOrders(orders []api.Order) {
	for i := 1; i < len(orders); i++ {
		for j := i; j > 0 && orders[j].UpdatedAt.After(orders[j-1].UpdatedAt); j-- {
			orders[j], orders[j-1] = orders[j-1], orders[j]
		}
	}
}

// bundle is one wired implementation over one fake.
type bundle struct {
	fake   *memory
	quoter api.Quoter
	orders api.OrderManager
	wallet api.Wallet
	pay    api.Pay
}

// Run exercises every contract with one positive and one decisive negative case.
func Run[T any](t *testing.T, newBilling func(api.Deps) (T, error)) {
	t.Helper()

	setup := func(t *testing.T) *bundle {
		t.Helper()
		fake := newMemory()
		built, err := newBilling(fake.deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asAny := any(built)
		quoter, ok := asAny.(api.Quoter)
		if !ok {
			t.Fatalf("%T does not implement api.Quoter", built)
		}
		orders, ok := asAny.(api.OrderManager)
		if !ok {
			t.Fatalf("%T does not implement api.OrderManager", built)
		}
		wallet, ok := asAny.(api.Wallet)
		if !ok {
			t.Fatalf("%T does not implement api.Wallet", built)
		}
		pay, ok := asAny.(api.Pay)
		if !ok {
			t.Fatalf("%T does not implement api.Pay", built)
		}
		return &bundle{fake: fake, quoter: quoter, orders: orders, wallet: wallet, pay: pay}
	}
	ctx := context.Background()

	t.Run("quote_text_uses_the_documented_formula", func(t *testing.T) {
		b := setup(t)
		quote, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability:        "text",
			Text:              "Hello, world!",
			TokenMicrocredits: bigOf(12345),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		// (13 runes + 3) / 4 = 4 prompt tokens, default 4096 output tokens.
		want := bigOf((4 + 4096) * 12345)
		if quote.Microcredits.Cmp(&want) != 0 {
			t.Fatalf("quote = %s, want %s", quote.Microcredits.String(), want.String())
		}
		if len(quote.Lines) < 2 {
			t.Fatalf("breakdown missing: %+v", quote.Lines)
		}
	})

	t.Run("quote_rejects_an_unknown_capability", func(t *testing.T) {
		b := setup(t)
		if _, err := b.quoter.Quote(ctx, api.QuoteRequest{Capability: "audio"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("want ErrInvalidRequest, got %v", err)
		}
	})

	t.Run("reserve_and_settle_move_the_balance_once", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "k1", Microcredits: bigOf(400),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.Status != "reserved" {
			t.Fatalf("status = %q", order.Status)
		}
		account, err := b.wallet.Account(ctx, "u1")
		if err != nil {
			t.Fatalf("account: %v", err)
		}
		if account.AvailableMicrocredits.Int64() != 600 || account.ReservedMicrocredits.Int64() != 400 {
			t.Fatalf("account after reserve = %s/%s",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		if _, err := b.orders.Settle(ctx, order.ID, bigOf(250)); err != nil {
			t.Fatalf("settle: %v", err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 600 || account.ReservedMicrocredits.Int64() != 150 {
			t.Fatalf("account after settle = %s/%s",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
	})

	t.Run("income_filter_returns_the_seven_credit_types", func(t *testing.T) {
		b := setup(t)
		for _, entryType := range strings.Split(incomeSeven, "|") {
			entry := api.LedgerEntry{
				ID:           "seed-" + entryType,
				UserID:       "u1",
				EntryType:    entryType,
				ReferenceKey: "seed:" + entryType,
			}
			entry.AmountMicrocredits = bigOf(10)
			if _, _, err := b.fake.Apply(ctx, entry, bigOf(10), big.Int{}); err != nil {
				t.Fatalf("seed %s: %v", entryType, err)
			}
		}
		if _, _, err := b.fake.Apply(ctx, api.LedgerEntry{ID: "hold", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "seed:hold", AmountMicrocredits: bigOf(5)}, bigOf(-5), bigOf(5)); err != nil {
			t.Fatalf("seed hold: %v", err)
		}
		if _, _, err := b.fake.Apply(ctx, api.LedgerEntry{ID: "expense", UserID: "u1", EntryType: "order_settle", ReferenceKey: "seed:settle"}, big.Int{}, bigOf(-5)); err != nil {
			t.Fatalf("seed expense: %v", err)
		}
		entries, total, err := b.wallet.Ledger(ctx, "u1", "income", 100, 0)
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		if total != 7 || len(entries) != 7 {
			t.Fatalf("income filter = %d/%d entries, want 7", total, len(entries))
		}
		for _, entry := range entries {
			if !strings.Contains(incomeSeven, entry.EntryType) {
				t.Fatalf("expense type %q leaked into income", entry.EntryType)
			}
		}
	})

	t.Run("reserve_replay_moves_the_balance_once", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		request := api.ReserveRequest{UserID: "u1", Capability: "text", IdempotencyKey: "same", Microcredits: bigOf(100)}
		first, err := b.orders.Reserve(ctx, request)
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		second, err := b.orders.Reserve(ctx, request)
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if first.ID != second.ID {
			t.Fatalf("replay minted a second order: %s vs %s", first.ID, second.ID)
		}
		_, total, err := b.wallet.Ledger(ctx, "u1", "", 100, 0)
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		if total != 2 { // the grant plus exactly one hold
			t.Fatalf("ledger rows = %d, want 2", total)
		}
	})

	t.Run("settle_above_the_hold_is_refused", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{UserID: "u1", Capability: "text", IdempotencyKey: "over", Microcredits: bigOf(300)})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.Settle(ctx, order.ID, bigOf(301)); !errors.Is(err, api.ErrInsufficientCredits) {
			t.Fatalf("want ErrInsufficientCredits, got %v", err)
		}
		_, total, _ := b.wallet.Ledger(ctx, "u1", "", 100, 0)
		if total != 2 {
			t.Fatalf("over-settle wrote a ledger row: %d", total)
		}
	})

	t.Run("refund_above_the_remainder_is_refused", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{UserID: "u1", Capability: "text", IdempotencyKey: "refund", Microcredits: bigOf(300)})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.Settle(ctx, order.ID, bigOf(200)); err != nil {
			t.Fatalf("settle: %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(101), "admin", "too much"); !errors.Is(err, api.ErrRefundExceeds) {
			t.Fatalf("want ErrRefundExceeds, got %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(100), "admin", "release"); err != nil {
			t.Fatalf("refund: %v", err)
		}
	})

	t.Run("redeem_is_a_single_use_code", func(t *testing.T) {
		b := setup(t)
		batch, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 2, "launch")
		if err != nil {
			t.Fatalf("batch: %v", err)
		}
		if len(batch.Codes) != 2 || len(batch.Codes[0]) != 32 {
			t.Fatalf("batch codes = %+v", batch.Codes)
		}
		account, err := b.wallet.Redeem(ctx, "u1", batch.Codes[0], "127.0.0.1")
		if err != nil {
			t.Fatalf("redeem: %v", err)
		}
		if account.AvailableMicrocredits.Int64() != 250 {
			t.Fatalf("redeemed = %s", account.AvailableMicrocredits.String())
		}
		if _, err := b.wallet.Redeem(ctx, "u2", batch.Codes[0], "127.0.0.1"); err == nil {
			t.Fatal("the same code was redeemed twice")
		}
	})

	t.Run("payment_topup_credits_once", func(t *testing.T) {
		b := setup(t)
		b.fake.products["p1"] = api.Product{ID: "p1", Name: "starter", PriceCents: 1000, Currency: "CNY", Stock: 2, Active: true, Microcredits: bigOf(500)}
		order, err := b.pay.CreateOrder(ctx, "u1", "p1", "pay-1")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if order.ProviderOrderID == "" {
			t.Fatalf("provider order id missing: %+v", order)
		}
		notification := api.Notification{ProviderOrderID: order.ProviderOrderID, Signature: "good", Raw: []byte("{}")}
		if _, err := b.pay.HandleNotify(ctx, notification); err != nil {
			t.Fatalf("notify: %v", err)
		}
		if _, err := b.pay.HandleNotify(ctx, notification); err != nil {
			t.Fatalf("notify replay: %v", err)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 500 {
			t.Fatalf("credited = %s, want 500", account.AvailableMicrocredits.String())
		}
		entries, _, _ := b.wallet.Ledger(ctx, "u1", "payment_topup", 10, 0)
		if len(entries) != 1 {
			t.Fatalf("payment_topup rows = %d", len(entries))
		}
	})

	t.Run("closing_an_unpaid_order_returns_its_stock", func(t *testing.T) {
		b := setup(t)
		b.fake.products["p1"] = api.Product{ID: "p1", PriceCents: 100, Stock: 3, Active: true, Microcredits: bigOf(50)}
		order, err := b.pay.CreateOrder(ctx, "u1", "p1", "pay-close")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if b.fake.products["p1"].Stock != 2 {
			t.Fatalf("stock after create = %d", b.fake.products["p1"].Stock)
		}
		if _, err := b.pay.HandleNotify(ctx, api.Notification{ProviderOrderID: order.ProviderOrderID, Signature: "good", Raw: []byte("close")}); err != nil {
			t.Fatalf("notify: %v", err)
		}
		if b.fake.products["p1"].Stock != 3 {
			t.Fatalf("stock after close = %d, want 3", b.fake.products["p1"].Stock)
		}
	})

	t.Run("reconciliation_export_neutralizes_formulas", func(t *testing.T) {
		b := setup(t)
		b.fake.settle = []api.PaymentOrder{{ProviderOrderID: "=HYPERLINK(\"http://evil\")", AmountCents: 100, Status: "paid"}}
		report, err := b.pay.Reconcile(ctx, "2026-12-13")
		if err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if report.Checked != 1 || report.Mismatched != 1 {
			t.Fatalf("report = %+v", report)
		}
		csvBody, err := b.pay.ExportCSV(ctx, "2026-12-13")
		if err != nil {
			t.Fatalf("export: %v", err)
		}
		if !strings.Contains(string(csvBody), "'=HYPERLINK") {
			t.Fatalf("csv formula not neutralized: %s", csvBody)
		}
		if !strings.HasPrefix(string(csvBody), "day,kind,payment_order_id,detail") {
			t.Fatalf("csv header missing: %s", csvBody)
		}
	})

	t.Run("ledger_page_is_bounded", func(t *testing.T) {
		b := setup(t)
		if _, _, err := b.wallet.Ledger(ctx, "u1", "", 101, 0); !errors.Is(err, api.ErrLimitExceeded) {
			t.Fatalf("want ErrLimitExceeded, got %v", err)
		}
	})

	t.Run("contract_shape_is_stable", func(t *testing.T) {
		want := map[string]int{"Quoter": 1, "OrderManager": 6, "Wallet": 5, "Pay": 4}
		for name, methods := range want {
			iface := reflect.TypeOf((*any)(nil)).Elem()
			_ = iface
			var got int
			switch name {
			case "Quoter":
				got = reflect.TypeOf((*api.Quoter)(nil)).Elem().NumMethod()
			case "OrderManager":
				got = reflect.TypeOf((*api.OrderManager)(nil)).Elem().NumMethod()
			case "Wallet":
				got = reflect.TypeOf((*api.Wallet)(nil)).Elem().NumMethod()
			case "Pay":
				got = reflect.TypeOf((*api.Pay)(nil)).Elem().NumMethod()
			}
			if got != methods {
				t.Fatalf("%s has %d methods, want %d", name, got, methods)
			}
		}
	})
}
