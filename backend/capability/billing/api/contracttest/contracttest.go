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
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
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
	notify   map[string]notificationRow
	backoff  map[string]backoffRow
	profiles map[string]profileRow
	bindings map[string]string
	commits  map[string]api.CommissionRequest
	runs     []api.ReconcileReport
	facts    map[string]api.Incident
	settle   []api.PaymentOrder
	audit    *auditRecorder
}

// auditRecorder is the zero-IO audit sink: it records what the governance hooks
// append, and can fail the next append to exercise the rollback path.
type auditRecorder struct {
	mu       sync.Mutex
	entries  []auditmodel.Entry
	FailNext error
}

// AuditRecorder is the zero-IO audit sink a test can inspect or make fail.
type AuditRecorder = auditRecorder

// NewDeps returns a fresh zero-IO dependency set plus the audit recorder it
// feeds. Integration tests start from it and replace the persistence ports with
// a real store, so they never have to name api.Deps directly (guard G3).
func NewDeps() (api.Deps, *AuditRecorder) {
	m := newMemory()
	return m.deps(), m.audit
}

func (a *auditRecorder) AppendTx(_ context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	if txn == nil {
		return errors.New("contracttest: AppendTx requires an open transaction")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.FailNext != nil {
		err := a.FailNext
		a.FailNext = nil
		return err
	}
	a.entries = append(a.entries, entry)
	return nil
}

func (a *auditRecorder) Entries() []auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditmodel.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// memTx is the transaction token the in-memory ports hand to a then callback.
type memTx struct{}

func (memTx) Exec(_ context.Context, _ string, _ ...any) (int64, error) { return 0, nil }
func (memTx) Query(_ context.Context, _ string, _ ...any) (tx.Rows, error) {
	return nil, errors.New("contracttest: no query expected on memTx")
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

type backoffRow struct {
	until   time.Time
	attempt int
}

// notificationRow is one payment_notifications inbox row of the in-memory
// implementation: the replayable notification plus its inbox status.
type notificationRow struct {
	notification api.Notification
	status       string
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
		notify:   map[string]notificationRow{},
		backoff:  map[string]backoffRow{},
		profiles: map[string]profileRow{},
		bindings: map[string]string{},
		commits:  map[string]api.CommissionRequest{},
		facts:    map[string]api.Incident{},
		audit:    &auditRecorder{},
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
		Audit:      m.audit,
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
	return m.ApplyThen(context.Background(), entry, availableDelta, reservedDelta, nil)
}

func (m *memory) ApplyThen(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int, then func(tx.Tx) error) (api.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	saved := m.snapshotLocked()
	account, applied, err := m.applyLocked(entry, availableDelta, reservedDelta)
	if err != nil {
		return api.Account{}, false, err
	}
	if applied && then != nil {
		if err := then(memTx{}); err != nil {
			m.restoreLocked(saved)
			return api.Account{}, false, err
		}
	}
	return account, applied, nil
}

// applyLocked is Apply without the lock, shared with the atomic commits below.
func (m *memory) applyLocked(entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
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
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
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

// memorySnapshot is the state CommitNew / CommitTransition restore when an
// entry fails: the order write and every ledger row commit together, like the
// SQL adapter's one transaction.
type memorySnapshot struct {
	accounts map[string]accountRow
	refs     map[string]string
	entries  map[string][]api.LedgerEntry
	orders   map[string]api.Order
	orderKey map[string]string
}

func (m *memory) snapshotLocked() memorySnapshot {
	state := memorySnapshot{
		accounts: make(map[string]accountRow, len(m.accounts)),
		refs:     make(map[string]string, len(m.refs)),
		entries:  make(map[string][]api.LedgerEntry, len(m.entries)),
		orders:   make(map[string]api.Order, len(m.orders)),
		orderKey: make(map[string]string, len(m.orderKey)),
	}
	for key, row := range m.accounts {
		state.accounts[key] = *row
	}
	for key, value := range m.refs {
		state.refs[key] = value
	}
	for key, value := range m.entries {
		state.entries[key] = append([]api.LedgerEntry(nil), value...)
	}
	for key, value := range m.orders {
		state.orders[key] = value
	}
	for key, value := range m.orderKey {
		state.orderKey[key] = value
	}
	return state
}

func (m *memory) restoreLocked(state memorySnapshot) {
	m.accounts = make(map[string]*accountRow, len(state.accounts))
	for key, row := range state.accounts {
		copied := row
		m.accounts[key] = &copied
	}
	m.refs, m.entries, m.orders, m.orderKey = state.refs, state.entries, state.orders, state.orderKey
}

// applyEntriesLocked applies each committed entry with its stored deltas; a
// duplicate reference or a negative balance fails the whole commit.
func (m *memory) applyEntriesLocked(entries []api.LedgerEntry) error {
	for _, entry := range entries {
		if _, applied, err := m.applyLocked(entry, entry.AvailableDeltaMicrocredits, entry.ReservedDeltaMicrocredits); err != nil {
			return err
		} else if !applied {
			return fmt.Errorf("contracttest: ledger reference %q already exists", entry.ReferenceKey)
		}
	}
	return nil
}

func (m *memory) CommitNew(_ context.Context, order api.Order, entries []api.LedgerEntry) (api.Order, bool, error) {
	return m.CommitNewThen(context.Background(), order, entries, nil)
}

func (m *memory) CommitNewThen(_ context.Context, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := order.UserID + "\x00" + order.IdempotencyKey
	if existingID, ok := m.orderKey[key]; ok {
		return m.orders[existingID], false, nil
	}
	saved := m.snapshotLocked()
	m.orderKey[key] = order.ID
	m.orders[order.ID] = order
	if err := m.applyEntriesLocked(entries); err != nil {
		m.restoreLocked(saved)
		return api.Order{}, false, err
	}
	if then != nil {
		if err := then(memTx{}); err != nil {
			m.restoreLocked(saved)
			return api.Order{}, false, err
		}
	}
	return order, true, nil
}

func (m *memory) CommitTransition(_ context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry) (api.Order, error) {
	return m.CommitTransitionThen(context.Background(), currentStatus, order, entries, nil)
}

func (m *memory) CommitTransitionThen(_ context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.orders[order.ID]
	if !ok {
		return api.Order{}, api.ErrNotFound
	}
	if current.Status != currentStatus {
		return api.Order{}, api.ErrIllegalTransition
	}
	saved := m.snapshotLocked()
	m.orders[order.ID] = order
	if err := m.applyEntriesLocked(entries); err != nil {
		m.restoreLocked(saved)
		return api.Order{}, err
	}
	if then != nil {
		if err := then(memTx{}); err != nil {
			m.restoreLocked(saved)
			return api.Order{}, err
		}
	}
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

func (m *memory) ScanCreatedBefore(_ context.Context, statuses []string, beforeCreatedAt time.Time, beforeID string, limit int) ([]api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Order, 0, len(m.orders))
	for _, order := range m.orders {
		if !contains(statuses, order.Status) {
			continue
		}
		if !beforeCreatedAt.IsZero() {
			if order.CreatedAt.After(beforeCreatedAt) {
				continue
			}
			if order.CreatedAt.Equal(beforeCreatedAt) && order.ID >= beforeID {
				continue
			}
		}
		out = append(out, order)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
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
	for i := range m.runs {
		if m.runs[i].Day == report.Day {
			m.runs[i] = report
			return nil
		}
	}
	m.runs = append(m.runs, report)
	return nil
}

// ---- api.Backoff ----

func (m *memory) Load(_ context.Context, key string) (time.Time, int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.backoff[key]
	return row.until, row.attempt, ok, nil
}

func (m *memory) Store(_ context.Context, key string, until time.Time, attempt int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.backoff[key] = backoffRow{until: until, attempt: attempt}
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
	return m.PublishBatchThen(context.Background(), batch, nil)
}

func (m *memory) PublishBatchThen(_ context.Context, batch api.RedeemBatch, then func(tx.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, code := range batch.Codes {
		if _, exists := m.codes[code]; exists {
			return api.ErrInvalidRequest
		}
		m.codes[code] = codeRow{batchID: batch.ID, amount: batch.Microcredits.Int64()}
	}
	m.batches[batch.ID] = batch
	if then != nil {
		if err := then(memTx{}); err != nil {
			// Undo this batch's codes and the batch row: a failed audit must not
			// leave a published batch behind.
			for _, code := range batch.Codes {
				delete(m.codes, code)
			}
			delete(m.batches, batch.ID)
			return err
		}
	}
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

func (m *memory) CommitPaid(_ context.Context, order api.PaymentOrder, expectedStatus string, entry api.LedgerEntry) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.payments[order.ID]
	if !ok {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if current.Status != expectedStatus {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if order.TradeNo != "" {
		for id, other := range m.payments {
			if id != order.ID && other.Provider == order.Provider && other.TradeNo == order.TradeNo {
				return api.PaymentOrder{}, api.ErrInvalidRequest
			}
		}
	}
	if _, applied, err := m.applyLocked(entry, entry.AvailableDeltaMicrocredits, entry.ReservedDeltaMicrocredits); err != nil {
		return api.PaymentOrder{}, err
	} else if !applied {
		return api.PaymentOrder{}, api.ErrInvalidRequest
	}
	m.payments[order.ID] = order
	return order, nil
}

func (m *memory) PaidOn(_ context.Context, day string) ([]api.PaymentOrder, error) {
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return nil, err
	}
	end := start.AddDate(0, 0, 1)
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.PaymentOrder
	for _, order := range m.payments {
		if order.Status != "paid" {
			continue
		}
		if order.UpdatedAt.Before(start) || !order.UpdatedAt.Before(end) {
			continue
		}
		out = append(out, order)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memory) Expired(_ context.Context, before time.Time, limit int) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.PaymentOrder
	for _, order := range m.payments {
		if order.Status == "pending" && !order.CreatedAt.After(before) {
			out = append(out, order)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memory) NotificationAttempts(_ context.Context, provider, eventID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.notify[provider+"\x00"+eventID]
	if !ok {
		return 0, nil
	}
	return row.notification.Attempts, nil
}

func (m *memory) RecordNotificationFailure(_ context.Context, _ string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if notification.Provider == "" || notification.EventID == "" {
		return errors.New("contracttest: notification provider and event id are required")
	}
	key := notification.Provider + "\x00" + notification.EventID
	row, ok := m.notify[key]
	if !ok {
		row = notificationRow{notification: api.Notification{
			Provider: notification.Provider, EventID: notification.EventID, ReceivedAt: at,
		}}
	}
	row.status = "failed"
	if nextAttemptAt.IsZero() {
		row.status = "exhausted"
	}
	row.notification.Provider = notification.Provider
	row.notification.EventID = notification.EventID
	row.notification.ProviderOrderID = notification.ProviderOrderID
	row.notification.Signature = notification.Signature
	row.notification.Raw = append([]byte(nil), notification.Raw...)
	row.notification.Attempts = attempts
	row.notification.NextAttemptAt = nextAttemptAt
	row.notification.LastError = lastError
	m.notify[key] = row
	return nil
}

func (m *memory) DueNotifications(_ context.Context, now time.Time, limit int) ([]api.Notification, error) {
	if limit <= 0 {
		limit = 32
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []api.Notification
	for _, row := range m.notify {
		if row.status != "failed" || row.notification.NextAttemptAt.IsZero() || row.notification.NextAttemptAt.After(now) {
			continue
		}
		due = append(due, row.notification)
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].NextAttemptAt.Equal(due[j].NextAttemptAt) {
			if due[i].Provider != due[j].Provider {
				return due[i].Provider < due[j].Provider
			}
			return due[i].EventID < due[j].EventID
		}
		return due[i].NextAttemptAt.Before(due[j].NextAttemptAt)
	})
	if len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

func (m *memory) MarkNotificationProcessed(_ context.Context, provider, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := provider + "\x00" + eventID
	row, ok := m.notify[key]
	if !ok {
		return nil
	}
	row.status = "processed"
	row.notification.NextAttemptAt = time.Time{}
	row.notification.LastError = ""
	m.notify[key] = row
	return nil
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

func (m *memory) Binding(_ context.Context, referredUserID string) (string, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	referrer, ok := m.bindings[referredUserID]
	if !ok {
		return "", 0, nil
	}
	for _, row := range m.profiles {
		if row.userID == referrer {
			return referrer, row.bps, nil
		}
	}
	return referrer, 0, nil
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

// assertQuoteLinesSumToTotal checks the breakdown invariant of every quote:
// the component lines, including the optional multiplier adjustment, add up to
// the quoted total.
func assertQuoteLinesSumToTotal(t *testing.T, quote api.Quote) {
	t.Helper()
	sum := new(big.Int)
	for i := range quote.Lines {
		sum.Add(sum, &quote.Lines[i].Microcredits)
	}
	if sum.Cmp(&quote.Microcredits) != 0 {
		t.Fatalf("quote lines sum to %s, total is %s", sum.String(), quote.Microcredits.String())
	}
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
		if quote.Capability != "text" || quote.BillingMode != "token" || quote.OutputTokens != 4096 || quote.Quantity != 4+4096 {
			t.Fatalf("quote header = %+v", quote)
		}
		assertQuoteLinesSumToTotal(t, quote)
	})

	t.Run("quote_video_uses_the_documented_formula", func(t *testing.T) {
		b := setup(t)
		quote, err := b.quoter.Quote(ctx, api.QuoteRequest{Capability: "video", TokenMicrocredits: bigOf(1)})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		// 15000ms * 1024*1024 pixels * 24 / 1_024_000 = 368640 formula tokens, +10%.
		if quote.Capability != "video" || quote.BillingMode != "token" || quote.OutputTokens != 405504 || quote.Quantity != 405504 {
			t.Fatalf("quote header = %+v", quote)
		}
		if want := bigOf(405504); quote.Microcredits.Cmp(&want) != 0 {
			t.Fatalf("quote = %s, want %s", quote.Microcredits.String(), want.String())
		}
		assertQuoteLinesSumToTotal(t, quote)
	})

	t.Run("quote_image_fixed_uses_image_count_and_unit_price", func(t *testing.T) {
		b := setup(t)
		quote, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability:               "image",
			BillingMode:              "fixed",
			ImageCount:               3,
			UnitPriceMicrocredits:    bigOf(250_000),
			MultiplierBPS:            9000,
			PriceCurrency:            "CNY",
			CurrencyRateMicrocredits: bigOf(140_000),
		})
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		// 3 images * 250000 microcredits * 9000 / 10000 = 675000 (floor).
		want := bigOf(675_000)
		if quote.Microcredits.Cmp(&want) != 0 {
			t.Fatalf("quote = %s, want %s", quote.Microcredits.String(), want.String())
		}
		if quote.Capability != "image" || quote.BillingMode != "fixed" || quote.Quantity != 3 || quote.OutputTokens != 0 {
			t.Fatalf("quote header = %+v", quote)
		}
		if quote.UnitPriceMicrocredits.Int64() != 250_000 || quote.MultiplierBPS != 9000 {
			t.Fatalf("quote price snapshot = %+v", quote)
		}
		if quote.PriceCurrency != "CNY" || quote.CurrencyRateMicrocredits.Int64() != 140_000 {
			t.Fatalf("quote currency snapshot = %q / %s", quote.PriceCurrency, quote.CurrencyRateMicrocredits.String())
		}
		assertQuoteLinesSumToTotal(t, quote)
	})

	t.Run("quote_image_defaults_to_fixed_and_accepts_the_fixed_request_alias", func(t *testing.T) {
		b := setup(t)
		defaulted, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability: "image", ImageCount: 2, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("defaulted quote: %v", err)
		}
		if defaulted.BillingMode != "fixed" || defaulted.Quantity != 2 || defaulted.Microcredits.Int64() != 200 {
			t.Fatalf("defaulted image quote = %+v", defaulted)
		}
		aliased, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability: "image", BillingMode: "fixed_request", ImageCount: 2, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("alias quote: %v", err)
		}
		if aliased.BillingMode != "fixed" || aliased.Quantity != 2 || aliased.Microcredits.Int64() != 200 {
			t.Fatalf("fixed_request image quote = %+v", aliased)
		}
	})

	t.Run("quote_per_second_bills_whole_seconds_and_echoes_currency", func(t *testing.T) {
		b := setup(t)
		// 2500ms rounds up to 3 seconds; 3 * 1000 * 9500 / 10000 = 2850 (floor).
		video, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability:               "video",
			BillingMode:              "per_second",
			DurationMillis:           2500,
			UnitPriceMicrocredits:    bigOf(1000),
			MultiplierBPS:            9500,
			PriceCurrency:            "USD",
			CurrencyRateMicrocredits: bigOf(700_000),
		})
		if err != nil {
			t.Fatalf("video quote: %v", err)
		}
		want := bigOf(2850)
		if video.Microcredits.Cmp(&want) != 0 {
			t.Fatalf("video quote = %s, want %s", video.Microcredits.String(), want.String())
		}
		if video.Capability != "video" || video.BillingMode != "per_second" || video.Quantity != 3 || video.OutputTokens != 0 {
			t.Fatalf("video quote header = %+v", video)
		}
		if video.UnitPriceMicrocredits.Int64() != 1000 || video.MultiplierBPS != 9500 {
			t.Fatalf("video price snapshot = %+v", video)
		}
		if video.PriceCurrency != "USD" || video.CurrencyRateMicrocredits.Int64() != 700_000 {
			t.Fatalf("video currency snapshot = %q / %s", video.PriceCurrency, video.CurrencyRateMicrocredits.String())
		}
		assertQuoteLinesSumToTotal(t, video)

		// Audio uses Quantity seconds when it is set.
		audio, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability: "audio", BillingMode: "per_second", Quantity: 4, UnitPriceMicrocredits: bigOf(500),
			PriceCurrency: "CNY", CurrencyRateMicrocredits: bigOf(140_000),
		})
		if err != nil {
			t.Fatalf("audio quote: %v", err)
		}
		if audio.BillingMode != "per_second" || audio.Quantity != 4 || audio.Microcredits.Int64() != 2000 {
			t.Fatalf("audio per_second quote = %+v", audio)
		}
		if audio.PriceCurrency != "CNY" || audio.CurrencyRateMicrocredits.Int64() != 140_000 {
			t.Fatalf("audio currency snapshot = %q / %s", audio.PriceCurrency, audio.CurrencyRateMicrocredits.String())
		}
		assertQuoteLinesSumToTotal(t, audio)
	})

	t.Run("quote_rejects_an_unknown_capability", func(t *testing.T) {
		b := setup(t)
		// audio is a real capability but has no token formula and no default
		// billing mode, so a mode-less audio request is refused just like an
		// unknown capability.
		if _, err := b.quoter.Quote(ctx, api.QuoteRequest{Capability: "audio"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("mode-less audio: want ErrInvalidRequest, got %v", err)
		}
		if _, err := b.quoter.Quote(ctx, api.QuoteRequest{Capability: "embedding"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("unknown capability: want ErrInvalidRequest, got %v", err)
		}
	})

	t.Run("quote_rejects_invalid_fixed_and_per_second_inputs", func(t *testing.T) {
		b := setup(t)
		cases := []struct {
			name string
			req  api.QuoteRequest
		}{
			{"token image", api.QuoteRequest{Capability: "image", BillingMode: "token", UnitPriceMicrocredits: bigOf(1)}},
			{"per_second text", api.QuoteRequest{Capability: "text", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(1)}},
			{"image count above 20", api.QuoteRequest{Capability: "image", BillingMode: "fixed", ImageCount: 21, UnitPriceMicrocredits: bigOf(1)}},
			{"per_second without quantity or duration", api.QuoteRequest{Capability: "video", BillingMode: "per_second", UnitPriceMicrocredits: bigOf(1)}},
			{"negative unit price", api.QuoteRequest{Capability: "audio", BillingMode: "fixed", UnitPriceMicrocredits: bigOf(-1)}},
			{"negative currency rate", api.QuoteRequest{Capability: "video", BillingMode: "per_second", Quantity: 1, UnitPriceMicrocredits: bigOf(1), CurrencyRateMicrocredits: bigOf(-1)}},
			{"unknown billing mode", api.QuoteRequest{Capability: "text", BillingMode: "fixed-request"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := b.quoter.Quote(ctx, tc.req); !errors.Is(err, api.ErrInvalidRequest) {
					t.Fatalf("want ErrInvalidRequest, got %v", err)
				}
			})
		}
	})

	t.Run("reserve_and_settle_move_the_balance_once", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "k1", Microcredits: bigOf(400),
			OutputTokenPriceMicrocredits: bigOf(1),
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
		// Token usage: 250 output tokens at 1 microcredit each = actual 250.
		// The 150 difference to the 400 hold is refunded inside Settle and the
		// order stays settled, so the final balance is 750 available / 0 held.
		settled, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 250})
		if err != nil {
			t.Fatalf("settle: %v", err)
		}
		if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 250 || settled.RefundedMicrocredits.Int64() != 150 {
			t.Fatalf("settled order = %+v, want settled at 250 with 150 refunded", settled)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 750 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("account after settle = %s/%s",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		// grant + reserve + settle + the settle-refund ledger row.
		if _, total, err := b.wallet.Ledger(ctx, "u1", "", 100, 0); err != nil || total != 4 {
			t.Fatalf("ledger total after settle = %d, err %v; want 4", total, err)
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

	t.Run("reserve_records_the_price_snapshot", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "video", IdempotencyKey: "snapshot",
			Microcredits: bigOf(400), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(300),
			MultiplierBPS: 12000, BillingMode: "token",
			PriceTierID: "tier-7", PriceTierVersion: 7, UserGroup: "pro", PriceCurrency: "USD",
			CurrencyRateMicrocredits: bigOf(720_000), VideoFormulaTokens: 123,
			ReferenceVideoDurationMillis: 5000, ReferenceVideoPixels: 921600,
			InputTokenPriceMicrocredits: bigOf(10), OutputTokenPriceMicrocredits: bigOf(30),
			CachedTokenPriceMicrocredits: bigOf(3), CacheWriteTokenPriceMicrocredits: bigOf(7),
			UnitPriceMicrocredits: bigOf(9),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.BillingMode != "token" || !order.UsageAvailable {
			t.Fatalf("mode/usage = %q/%v, want token/true", order.BillingMode, order.UsageAvailable)
		}
		if order.PriceTierID != "tier-7" || order.PriceTierVersion != 7 || order.UserGroup != "pro" || order.PriceCurrency != "USD" {
			t.Fatalf("tier snapshot = %q/%d/%q/%q", order.PriceTierID, order.PriceTierVersion, order.UserGroup, order.PriceCurrency)
		}
		if order.CurrencyRateMicrocredits.Int64() != 720_000 {
			t.Fatalf("currency rate = %s", order.CurrencyRateMicrocredits.String())
		}
		if order.VideoFormulaTokens != 123 || order.ReferenceVideoDurationMillis != 5000 || order.ReferenceVideoPixels != 921600 {
			t.Fatalf("video reference = %d/%d/%d", order.VideoFormulaTokens, order.ReferenceVideoDurationMillis, order.ReferenceVideoPixels)
		}
		if order.InputTokenPriceMicrocredits.Int64() != 10 || order.OutputTokenPriceMicrocredits.Int64() != 30 ||
			order.CachedTokenPriceMicrocredits.Int64() != 3 || order.CacheWriteTokenPriceMicrocredits.Int64() != 7 ||
			order.UnitPriceMicrocredits.Int64() != 9 {
			t.Fatalf("price snapshot = %d/%d/%d/%d/%d",
				order.InputTokenPriceMicrocredits.Int64(), order.OutputTokenPriceMicrocredits.Int64(),
				order.CachedTokenPriceMicrocredits.Int64(), order.CacheWriteTokenPriceMicrocredits.Int64(),
				order.UnitPriceMicrocredits.Int64())
		}
		if order.ReservedMicrocredits.Int64() != 400 || order.ChargeLimitMicrocredits.Int64() != 300 || order.MultiplierBPS != 12000 {
			t.Fatalf("amount snapshot = %s/%s/%d", order.ReservedMicrocredits.String(), order.ChargeLimitMicrocredits.String(), order.MultiplierBPS)
		}

		// Empty billing mode means token, zero multiplier means 1.0x, and the
		// optional user group / currency take the schema defaults.
		defaults, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "defaults",
			Microcredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("reserve defaults: %v", err)
		}
		if defaults.BillingMode != "token" || defaults.MultiplierBPS != 10000 || !defaults.UsageAvailable {
			t.Fatalf("defaults = mode %q bps %d usage %v, want token/10000/true",
				defaults.BillingMode, defaults.MultiplierBPS, defaults.UsageAvailable)
		}
		if defaults.UserGroup != "default" || defaults.PriceCurrency != "CNY" {
			t.Fatalf("defaults group/currency = %q/%q, want default/CNY", defaults.UserGroup, defaults.PriceCurrency)
		}
	})

	t.Run("settle_above_the_hold_is_refused", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "over", Microcredits: bigOf(300),
			OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		// A token charge above the hold is a supplement from available: 1001 of
		// usage needs 701 supplement, but only 700 is available after the hold.
		if _, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 1001}); !errors.Is(err, api.ErrInsufficientCredits) {
			t.Fatalf("want ErrInsufficientCredits, got %v", err)
		}
		_, total, _ := b.wallet.Ledger(ctx, "u1", "", 100, 0)
		if total != 2 {
			t.Fatalf("over-settle wrote a ledger row: %d", total)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 700 || account.ReservedMicrocredits.Int64() != 300 {
			t.Fatalf("refused supplement moved the balance: %s/%s",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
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
		// Whole refund only: before settlement the whole 300 hold is refundable.
		// A smaller amount is a partial refund (ErrInvalidRequest) and a larger
		// one exceeds the remainder (ErrRefundExceeds); neither writes anything.
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(299), "admin", "partial", "k-partial"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("partial refund: want ErrInvalidRequest, got %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(301), "admin", "too much", "k-over"); !errors.Is(err, api.ErrRefundExceeds) {
			t.Fatalf("over refund: want ErrRefundExceeds, got %v", err)
		}
		if _, total, _ := b.wallet.Ledger(ctx, "u1", "", 100, 0); total != 2 {
			t.Fatalf("refused refunds wrote ledger rows: total %d, want 2 (grant+reserve)", total)
		}
		refunded, err := b.orders.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-full")
		if err != nil {
			t.Fatalf("refund: %v", err)
		}
		if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 300 || refunded.RefundIdempotencyKey != "k-full" {
			t.Fatalf("refunded = %+v, want refunded at 300 with key k-full", refunded)
		}
		// The same key and amount replay the stored row without a second move.
		replay, err := b.orders.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-full")
		if err != nil || replay.Status != "refunded" || replay.RefundedMicrocredits.Int64() != 300 {
			t.Fatalf("refund replay = %+v, %v", replay, err)
		}
		// The same key with a different amount conflicts; a different key on a
		// refunded order is an illegal ordinary transition.
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(200), "admin", "release", "k-full"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("same key different amount: want ErrInvalidRequest, got %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-other"); !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("different key after refunded: want ErrIllegalTransition, got %v", err)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 1000 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("account after whole refund = %s/%s, want 1000/0",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		entries, _, err := b.wallet.Ledger(ctx, "u1", "order_refund", 10, 0)
		if err != nil || len(entries) != 1 || entries[0].ReferenceKey != "order:"+order.ID+":refund:k-full" {
			t.Fatalf("refund ledger = %+v, %v; want one row referenced order:<id>:refund:k-full", entries, err)
		}
	})

	t.Run("refund_after_settle_is_refused", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "settled-refund", Microcredits: bigOf(300),
			OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		settled, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 200})
		if err != nil {
			t.Fatalf("settle: %v", err)
		}
		if settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 100 {
			t.Fatalf("settled = %+v, want actual 200, refunded 100", settled)
		}
		// M-4: after settlement the remaining R-A-F is zero and the order is
		// terminal. The difference refund, the whole hold and any small amount
		// are all refused with ErrIllegalTransition and move nothing.
		for _, amount := range []int64{1, 100, 300} {
			if _, err := b.orders.Refund(ctx, order.ID, bigOf(amount), "admin", "late", fmt.Sprintf("k-late-%d", amount)); !errors.Is(err, api.ErrIllegalTransition) {
				t.Fatalf("refund %d after settle: want ErrIllegalTransition, got %v", amount, err)
			}
		}
		current, err := b.orders.Order(ctx, order.ID)
		if err != nil {
			t.Fatalf("order read: %v", err)
		}
		if current.Status != "settled" || current.ActualMicrocredits.Int64() != 200 ||
			current.RefundedMicrocredits.Int64() != 100 || current.RefundIdempotencyKey != "" {
			t.Fatalf("settled order changed by late refunds: %+v", current)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 800 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("account after settle and refused refunds = %s/%s, want 800/0",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		if _, total, _ := b.wallet.Ledger(ctx, "u1", "", 100, 0); total != 4 {
			t.Fatalf("ledger total after settle and refused refunds = %d, want 4", total)
		}
	})

	t.Run("order_read_returns_the_snapshot", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "read-model", Microcredits: bigOf(400),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(300), BillingMode: "token",
			PriceTierID: "tier-7", PriceTierVersion: 7, UserGroup: "pro", PriceCurrency: "USD",
			CurrencyRateMicrocredits: bigOf(720_000), OutputTokenPriceMicrocredits: bigOf(30),
			InputTokenPriceMicrocredits: bigOf(10), CachedTokenPriceMicrocredits: bigOf(3),
			CacheWriteTokenPriceMicrocredits: bigOf(7), UnitPriceMicrocredits: bigOf(9),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.MarkUncertain(ctx, order.ID, "provider timeout"); err != nil {
			t.Fatalf("uncertain: %v", err)
		}
		read, err := b.orders.Order(ctx, order.ID)
		if err != nil {
			t.Fatalf("order read: %v", err)
		}
		if read.ID != order.ID || read.UserID != "u1" || read.Status != "uncertain" || read.UncertainReason != "provider timeout" {
			t.Fatalf("order read = %+v", read)
		}
		if read.ReservedMicrocredits.Int64() != 400 || read.ActualMicrocredits.Sign() != 0 ||
			read.RefundedMicrocredits.Sign() != 0 || !read.ChargeLimitSet || read.ChargeLimitMicrocredits.Int64() != 300 ||
			!read.UsageAvailable || read.BillingMode != "token" || read.PriceTierID != "tier-7" ||
			read.OutputTokenPriceMicrocredits.Int64() != 30 || read.UnitPriceMicrocredits.Int64() != 9 {
			t.Fatalf("order read snapshot = %+v", read)
		}
		if _, err := b.orders.Order(ctx, "missing-order"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("unknown order read: want ErrNotFound, got %v", err)
		}
		if _, err := b.orders.Order(ctx, "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank order read: want ErrInvalidRequest, got %v", err)
		}
	})

	t.Run("restore_recomputes_and_is_idempotent", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "restore", Microcredits: bigOf(500),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(500), "admin", "whole", "k-restore"); err != nil {
			t.Fatalf("refund: %v", err)
		}
		// Empty actor is refused before anything moves.
		if _, err := b.orders.Restore(ctx, " ", api.SettleRequest{OrderID: order.ID, OutputTokens: 300}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("anonymous restore: want ErrInvalidRequest, got %v", err)
		}
		// 300 output tokens at 1 = 300, truncated to the 200 charge limit.
		restored, err := b.orders.Restore(ctx, "admin", api.SettleRequest{OrderID: order.ID, OutputTokens: 300})
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 ||
			restored.RefundedMicrocredits.Int64() != 300 || !restored.UsageAvailable ||
			restored.RefundIdempotencyKey != "" || !restored.RefundedAt.IsZero() || restored.OutputTokens != 300 {
			t.Fatalf("restored = %+v, want settled 200 / refunded 300 / usage true / key cleared", restored)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 800 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("account after restore = %s/%s, want 800/0",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		entries, _, _ := b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		if len(entries) != 1 || entries[0].ReferenceKey != "order:"+order.ID+":restore" || entries[0].AmountMicrocredits.Int64() != 200 {
			t.Fatalf("restore ledger = %+v, want one order_settle row at order:<id>:restore", entries)
		}
		// Replay returns the stored settled row and moves nothing.
		replay, err := b.orders.Restore(ctx, "admin", api.SettleRequest{OrderID: order.ID, OutputTokens: 999})
		if err != nil || replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 200 || replay.OutputTokens != 300 {
			t.Fatalf("restore replay = %+v, %v", replay, err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits.Int64() != 800 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("restore replay moved the balance: %s/%s",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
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
		notification := api.Notification{
			ProviderOrderID: order.ProviderOrderID,
			TradeNo:         "trade-1",
			PaidCents:       order.AmountCents,
			Currency:        order.Currency,
			Signature:       "good",
			Raw:             []byte("{}"),
		}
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

	t.Run("payment_credits_referral_commission_once", func(t *testing.T) {
		b := setup(t)
		b.fake.products["p1"] = api.Product{ID: "p1", Name: "starter", PriceCents: 1000, Currency: "CNY", Stock: 2, Active: true, Microcredits: bigOf(500)}
		b.fake.profiles["promo"] = profileRow{userID: "referrer", bps: 1500}
		if _, err := b.wallet.BindReferral(ctx, " PROMO ", "u1"); err != nil {
			t.Fatalf("bind: %v", err)
		}
		if _, err := b.wallet.BindReferral(ctx, "promo", "u1"); err != nil {
			t.Fatalf("same-binding replay: %v", err)
		}
		if _, err := b.wallet.BindReferral(ctx, "promo", "referrer"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("self-bind: want ErrInvalidRequest, got %v", err)
		}
		order, err := b.pay.CreateOrder(ctx, "u1", "p1", "pay-ref")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		notification := api.Notification{
			ProviderOrderID: order.ProviderOrderID,
			TradeNo:         "trade-ref",
			PaidCents:       order.AmountCents,
			Currency:        order.Currency,
			Signature:       "good",
			Raw:             []byte("{}"),
		}
		if _, err := b.pay.HandleNotify(ctx, notification); err != nil {
			t.Fatalf("notify: %v", err)
		}
		if _, err := b.pay.HandleNotify(ctx, notification); err != nil {
			t.Fatalf("notify replay: %v", err)
		}
		account, err := b.wallet.Account(ctx, "referrer")
		if err != nil {
			t.Fatalf("referrer account: %v", err)
		}
		if account.AvailableMicrocredits.Int64() != 75 {
			t.Fatalf("referrer commission = %s, want 75", account.AvailableMicrocredits.String())
		}
		commissions, _, err := b.wallet.Ledger(ctx, "referrer", "referral_commission", 10, 0)
		if err != nil || len(commissions) != 1 {
			t.Fatalf("referral_commission rows = %d, err %v", len(commissions), err)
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
		// AUDIT-1 explicit contract extension: OrderManager gained four audited
		// administrator order writes (AdminReserve, AdminMarkRunning,
		// AdminSettle, AdminMarkUncertain) so the admin HTTP surface can name
		// the live administrator actor in the same-transaction audit entry.
		// The open and trusted entries (Reserve/MarkRunning/Settle/
		// MarkUncertain) keep their non-audited semantics. This is the one
		// deliberate change to the frozen interface shape (8 -> 12), not a
		// drift: adding a top-level type or interface is still forbidden by the
		// api export budget.
		want := map[string]int{"Quoter": 1, "OrderManager": 12, "Wallet": 6, "Pay": 4}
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
