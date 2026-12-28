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
		"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	auditmodel "bashart/backend/foundation/audit"
	idgen "bashart/backend/foundation/id"
	"bashart/backend/foundation/tx"
)

const incomeSeven = "redeem|admin_grant|admin_adjustment|signup_bonus|checkin_bonus|payment_topup|referral_commission"

// memory is a zero-IO implementation of every billing port. The fact that it
// fits in one file is the evidence that api/ exposes ports, not a repository.
type memory struct {
	mu         sync.Mutex
	now        time.Time
	seq        int
	accounts   map[string]*accountRow
	refs       map[string]string
	entries    map[string][]api.LedgerEntry
	orders     map[string]api.Order
	orderKey   map[string]string
	batches    map[string]api.RedeemBatch
	codes      map[string]codeRow
	backoff    map[string]backoffRow
	facts      map[string]api.Incident
	audit      *auditRecorder
	cost       *api.CostSnapshot
	costErr    error
	costSource api.CostSource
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
	id        string
	batchID   string
	hash      string
	suffix    string
	amount    int64
	redeemed  string
	at        time.Time
	disabled  bool
	createdAt time.Time
}

const memoryCodeSuffixLen = 6

// memoryCodeHash/memoryCodeSuffix mirror the store's hashing and display-tail
// rule. The in-memory port is keyed by the hash, never by the plaintext code,
// so the contract itself cannot rely on plaintext storage.
func memoryCodeHash(code string) string {
	return idgen.HashHex("billing.redeem_code", strings.ToLower(strings.TrimSpace(code)))
}

func memoryCodeSuffix(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if len(normalized) <= memoryCodeSuffixLen {
		return normalized
	}
	return normalized[len(normalized)-memoryCodeSuffixLen:]
}

type backoffRow struct {
	until   time.Time
	attempt int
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
		batches:  map[string]api.RedeemBatch{},
		codes:    map[string]codeRow{},
		backoff:  map[string]backoffRow{},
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
		Now:        func() time.Time { return m.now },
		NewID:      m.newID,
		Thresholds: func(string) api.Thresholds { return api.Thresholds{} },
		Facts:      func(_ context.Context, ids []string) ([]api.Incident, error) { return m.incidents(ids), nil },
		Audit:      m.audit,
		CostSource: m.costSource,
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

func (m *memory) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64) (api.Account, bool, error) {
	return m.ApplyThen(context.Background(), entry, availableDelta, reservedDelta, nil)
}

func (m *memory) ApplyThen(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error) {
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

// ReverseThen mirrors the store's reversal landing point in memory: a stored
// reference key matches by body (user, order, amount); a mismatch is
// ErrReferenceKeyConflict, and an insufficient balance refuses the movement.
func (m *memory) ReverseThen(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	saved := m.snapshotLocked()
	account, applied, err := m.applyReversalLocked(entry, availableDelta, reservedDelta)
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

func (m *memory) applyReversalLocked(entry api.LedgerEntry, availableDelta, reservedDelta int64) (api.Account, bool, error) {
	for _, rows := range m.entries {
		for _, existing := range rows {
			if existing.ReferenceKey != entry.ReferenceKey {
				continue
			}
			if existing.UserID != entry.UserID || existing.OrderID != entry.OrderID ||
				existing.AmountMicrocredits != entry.AmountMicrocredits {
				return api.Account{}, false, api.ErrReferenceKeyConflict
			}
			return m.snapshot(entry.UserID), false, nil
		}
	}
	row := m.account(entry.UserID)
	nextAvailable := row.available + availableDelta
	nextReserved := row.reserved + reservedDelta
	if nextAvailable < 0 || nextReserved < 0 {
		return m.snapshot(entry.UserID), false, api.ErrInsufficientCredits
	}
	row.available = nextAvailable
	row.reserved = nextReserved
	row.version++
	m.refs[entry.ReferenceKey] = entry.ID
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
	entry.AvailableAfterMicrocredits = nextAvailable
	entry.ReservedAfterMicrocredits = nextReserved
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = m.now
	}
	m.entries[entry.UserID] = append(m.entries[entry.UserID], entry)
	return m.snapshot(entry.UserID), true, nil
}

// applyLocked is Apply without the lock, shared with the atomic commits below.
func (m *memory) applyLocked(entry api.LedgerEntry, availableDelta, reservedDelta int64) (api.Account, bool, error) {
	row := m.account(entry.UserID)
	if _, duplicate := m.refs[entry.ReferenceKey]; duplicate {
		return m.snapshot(entry.UserID), false, nil
	}
	nextAvailable := row.available + availableDelta
	nextReserved := row.reserved + reservedDelta
	if nextAvailable < 0 || nextReserved < 0 {
		return m.snapshot(entry.UserID), false, api.ErrInsufficientCredits
	}
	row.available = nextAvailable
	row.reserved = nextReserved
	row.version++
	m.refs[entry.ReferenceKey] = entry.ID
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
	entry.AvailableAfterMicrocredits = nextAvailable
	entry.ReservedAfterMicrocredits = nextReserved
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

// EntriesAll mirrors the store's cross-user ledger read: user, entry type and
// created_at day filters, newest first by created_at then id.
func (m *memory) EntriesAll(_ context.Context, filter api.LedgerFilter, limit, offset int) ([]api.LedgerEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	filtered := make([]api.LedgerEntry, 0)
	for userID, rows := range m.entries {
		if filter.UserID != "" && userID != filter.UserID {
			continue
		}
		for _, entry := range rows {
			if len(filter.EntryTypes) > 0 && !contains(filter.EntryTypes, entry.EntryType) {
				continue
			}
			day := entry.CreatedAt.UTC().Format("2006-01-02")
			if filter.FromDay != "" && day < filter.FromDay {
				continue
			}
			if filter.ToDay != "" && day > filter.ToDay {
				continue
			}
			filtered = append(filtered, entry)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].ID > filtered[j].ID
		}
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})
	total := int64(len(filtered))
	if offset >= len(filtered) {
		return []api.LedgerEntry{}, total, nil
	}
	filtered = filtered[offset:]
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, total, nil
}

// TotalsByUserIDs mirrors the store's ledger aggregate: recharge sums
// payment_topup, consumption nets order_settle against order_refund.
func (m *memory) TotalsByUserIDs(_ context.Context, userIDs []string) (map[string]api.AdminUserTotals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = struct{}{}
		}
	}
	out := make(map[string]api.AdminUserTotals, len(want))
	for userID, rows := range m.entries {
		if _, ok := want[userID]; !ok {
			continue
		}
		totals := out[userID]
		for _, entry := range rows {
			switch entry.EntryType {
			case api.EntryTypePaymentTopup:
				totals.RechargedMicrocredits += entry.AmountMicrocredits
			case api.EntryTypeOrderSettle:
				totals.ConsumedMicrocredits += entry.AmountMicrocredits
			case api.EntryTypeOrderRefund:
				totals.ConsumedMicrocredits -= entry.AmountMicrocredits
			}
		}
		out[userID] = totals
	}
	return out, nil
}

// TotalAvailableMicrocredits mirrors the store's aggregate account balance:
// available credits only, reserved excluded; an empty account set yields zero.
func (m *memory) TotalAvailableMicrocredits(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var total int64
	for _, row := range m.accounts {
		total += row.available
	}
	return total, nil
}

func (m *memory) snapshot(userID string) api.Account {
	row := m.account(userID)
	return api.Account{
		UserID:                userID,
		AvailableMicrocredits: row.available,
		ReservedMicrocredits:  row.reserved,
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
		hash := memoryCodeHash(code)
		if _, exists := m.codes[hash]; exists {
			return api.ErrInvalidRequest
		}
		m.codes[hash] = codeRow{
			id:        batch.ID + "-" + hash[:16],
			batchID:   batch.ID,
			hash:      hash,
			suffix:    memoryCodeSuffix(code),
			amount:    batch.Microcredits,
			createdAt: batch.CreatedAt,
		}
	}
	// Mirror the store: only the creation response carries the one-time
	// plaintext list; the retained batch row never exposes Codes again.
	stored := batch
	stored.Codes = nil
	m.batches[batch.ID] = stored
	if then != nil {
		if err := then(memTx{}); err != nil {
			// Undo this batch's codes and the batch row: a failed audit must not
			// leave a published batch behind.
			for _, code := range batch.Codes {
				delete(m.codes, memoryCodeHash(code))
			}
			delete(m.batches, batch.ID)
			return err
		}
	}
	return nil
}

func (m *memory) ClaimCode(_ context.Context, code, userID string, at time.Time) (api.RedeemClaim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	hash := memoryCodeHash(code)
	row, ok := m.codes[hash]
	if !ok {
		return api.RedeemClaim{}, api.ErrNotFound
	}
	if row.redeemed != "" || row.disabled {
		return api.RedeemClaim{}, api.ErrInvalidRequest
	}
	batch := m.batches[row.batchID]
	if !batch.ExpiresAt.IsZero() && !batch.ExpiresAt.After(at) {
		return api.RedeemClaim{}, api.ErrRedeemCodeExpired
	}
	row.redeemed = userID
	row.at = at
	m.codes[hash] = row
	return api.RedeemClaim{AmountMicrocredits: bigOf(row.amount), CodeHash: row.hash, CodeSuffix: row.suffix}, nil
}

// ListRedeemBatches mirrors the store's batch list: redeemed / available /
// expired counts and derived status, newest first by created_at then id. The
// keyword matches the batch id, note or a code suffix.
func (m *memory) ListRedeemBatches(_ context.Context, query api.RedeemBatchQuery, limit, offset int) ([]api.RedeemBatch, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	type tally struct{ redeemed, expired int }
	tallies := make(map[string]*tally, len(m.batches))
	for id, batch := range m.batches {
		tallies[id] = &tally{}
		_ = batch
	}
	for _, row := range m.codes {
		t, ok := tallies[row.batchID]
		if !ok {
			continue
		}
		if row.redeemed != "" {
			t.redeemed++
			continue
		}
		if expiry := m.batches[row.batchID].ExpiresAt; !expiry.IsZero() && !expiry.After(m.now) {
			t.expired++
		}
	}
	keyword := strings.TrimSpace(query.Keyword)
	out := make([]api.RedeemBatch, 0, len(m.batches))
	for _, batch := range m.batches {
		t := tallies[batch.ID]
		derived := batch
		derived.Codes = nil
		derived.RedeemedCount = t.redeemed
		derived.ExpiredCount = t.expired
		available := batch.Count - t.redeemed - t.expired
		if available < 0 {
			available = 0
		}
		derived.AvailableCount = available
		derived.Status = deriveFakeBatchStatus(derived, m.now)
		if query.Status != "" && derived.Status != query.Status {
			continue
		}
		if keyword != "" && !strings.Contains(batch.ID, keyword) && !strings.Contains(batch.Note, keyword) {
			matched := false
			for _, row := range m.codes {
				if row.batchID == batch.ID && strings.Contains(row.suffix, keyword) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, derived)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	total := int64(len(out))
	if offset >= len(out) {
		return []api.RedeemBatch{}, total, nil
	}
	out = out[offset:]
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

func deriveFakeBatchStatus(batch api.RedeemBatch, now time.Time) string {
	if batch.Disabled {
		return api.RedeemBatchDisabled
	}
	expired := !batch.ExpiresAt.IsZero() && !batch.ExpiresAt.After(now)
	if expired && batch.RedeemedCount < batch.Count {
		return api.RedeemBatchExpired
	}
	if batch.RedeemedCount == batch.Count {
		return api.RedeemBatchRedeemed
	}
	return api.RedeemBatchActive
}

// ListRedeemCodes mirrors the store's single-code list: batch filter, derived
// redeemed/unredeemed status, keyword on the suffix, newest first by created_at
// then id.
func (m *memory) ListRedeemCodes(_ context.Context, batchID string, query api.RedeemCodeQuery, limit, offset int) ([]api.RedeemCode, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keyword := strings.TrimSpace(query.Keyword)
	out := make([]api.RedeemCode, 0)
	for _, row := range m.codes {
		if row.batchID != batchID {
			continue
		}
		derived := api.RedeemCodeUnredeemed
		if row.redeemed != "" {
			derived = api.RedeemCodeRedeemed
		}
		if query.Status != "" && derived != query.Status {
			continue
		}
		if keyword != "" && !strings.Contains(row.suffix, keyword) {
			continue
		}
		item := api.RedeemCode{
			ID:                 row.id,
			BatchID:            row.batchID,
			CodeSuffix:         row.suffix,
			AmountMicrocredits: bigOf(row.amount),
			Status:             derived,
			RedeemedBy:         row.redeemed,
			CreatedAt:          row.createdAt,
			ExpiresAt:          m.batches[row.batchID].ExpiresAt,
		}
		if row.redeemed != "" {
			item.RedeemedAt = row.at
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	total := int64(len(out))
	if offset >= len(out) {
		return []api.RedeemCode{}, total, nil
	}
	out = out[offset:]
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

// GetRedeemCode reads one code by identity; an unknown id is ErrNotFound.
func (m *memory) GetRedeemCode(_ context.Context, codeID string) (api.RedeemCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.codes {
		if row.id == codeID {
			derived := api.RedeemCodeUnredeemed
			if row.redeemed != "" {
				derived = api.RedeemCodeRedeemed
			}
			item := api.RedeemCode{
				ID: row.id, BatchID: row.batchID, CodeSuffix: row.suffix,
				AmountMicrocredits: bigOf(row.amount), Status: derived,
				Disabled: row.disabled, RedeemedBy: row.redeemed, CreatedAt: row.createdAt,
				ExpiresAt: m.batches[row.batchID].ExpiresAt,
			}
			if row.redeemed != "" {
				item.RedeemedAt = row.at
			}
			return item, nil
		}
	}
	return api.RedeemCode{}, api.ErrNotFound
}

// DisableBatchThen flags one unredeemed batch and its unredeemed codes disabled.
func (m *memory) DisableBatchThen(_ context.Context, batchID, actor, _ string, at time.Time, then func(tx.Tx) error) (api.RedeemBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	batch, ok := m.batches[batchID]
	if !ok {
		return api.RedeemBatch{}, api.ErrNotFound
	}
	if batch.Disabled {
		return api.RedeemBatch{}, api.ErrIllegalTransition
	}
	batch.Disabled = true
	batch.DisabledBy = actor
	batch.DisabledAt = at
	m.batches[batchID] = batch
	for code, row := range m.codes {
		if row.batchID == batchID && row.redeemed == "" && !row.disabled {
			row.disabled = true
			m.codes[code] = row
		}
	}
	if then != nil {
		if err := then(memTx{}); err != nil {
			batch.Disabled = false
			m.batches[batchID] = batch
			for code, row := range m.codes {
				if row.batchID == batchID {
					row.disabled = false
					m.codes[code] = row
				}
			}
			return api.RedeemBatch{}, err
		}
	}
	return batch, nil
}

// DisableCodeThen flags one unredeemed code disabled.
func (m *memory) DisableCodeThen(_ context.Context, codeID, actor, _ string, at time.Time, then func(tx.Tx) error) (api.RedeemCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, row := range m.codes {
		if row.id != codeID {
			continue
		}
		if row.redeemed != "" || row.disabled {
			return api.RedeemCode{}, api.ErrIllegalTransition
		}
		row.disabled = true
		m.codes[hash] = row
		if then != nil {
			if err := then(memTx{}); err != nil {
				row.disabled = false
				m.codes[hash] = row
				return api.RedeemCode{}, err
			}
		}
		derived := api.RedeemCodeUnredeemed
		return api.RedeemCode{
			ID: row.id, BatchID: row.batchID, CodeSuffix: row.suffix,
			AmountMicrocredits: bigOf(row.amount), Status: derived,
			Disabled: true, DisabledBy: actor, DisabledAt: at, CreatedAt: row.createdAt,
			ExpiresAt: m.batches[row.batchID].ExpiresAt,
		}, nil
	}
	return api.RedeemCode{}, api.ErrNotFound
}

// ListOrders mirrors the store's administrator order list: exact filters plus
// substring keyword on id or idempotency key, newest first by created_at then id.
func (m *memory) ListOrders(_ context.Context, filter api.OrderFilter, limit, offset int) ([]api.Order, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Order, 0, len(m.orders))
	for _, order := range m.orders {
		if filter.UserID != "" && order.UserID != filter.UserID {
			continue
		}
		if filter.Capability != "" && order.Capability != filter.Capability {
			continue
		}
		if filter.Status != "" && order.Status != filter.Status {
			continue
		}
		if filter.Keyword != "" && !strings.Contains(order.ID, filter.Keyword) && !strings.Contains(order.IdempotencyKey, filter.Keyword) {
			continue
		}
		out = append(out, order)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	total := int64(len(out))
	if offset >= len(out) {
		return []api.Order{}, total, nil
	}
	out = out[offset:]
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

// CostSnapshot is the zero-IO injected cost source for the contract tests.
// A nil fake cost leaves every cost line unknown (nil); costErr aborts the
// reserve with a classified unavailable failure.
func (m *memory) CostSnapshot(_ context.Context, _ api.CostSnapshotRequest) (api.CostSnapshot, error) {
	if m.costErr != nil {
		return api.CostSnapshot{}, m.costErr
	}
	if m.cost == nil {
		return api.CostSnapshot{}, nil
	}
	return *m.cost, nil
}

// GetByIDs mirrors the store's batch read: existing orders only, aligned to
// the requested normalized ids; unknown ids are omitted.
func (m *memory) GetByIDs(_ context.Context, ids []string) ([]api.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Order, 0, len(ids))
	for _, id := range ids {
		if order, ok := m.orders[id]; ok {
			out = append(out, order)
		}
	}
	return out, nil
}

// ---- helpers ----

func bigOf(value int64) int64 {
	return value
}

// bigPtr returns a non-nil pointer to a microcredit amount, for the nullable
// cost snapshot fields.
func bigPtr(value int64) *int64 {
	out := value
	return &out
}

func fmtInt(value int64) string { return strconv.FormatInt(value, 10) }

// ptrEq reports a non-nil *int64 equal to v, preserving the nil=unknown B8
// semantics rather than treating nil as zero.
func ptrEq(p *int64, v int64) bool { return p != nil && *p == v }

// assertQuoteLinesSumToTotal checks the breakdown invariant of every quote:
// the component lines, including the optional multiplier adjustment, add up to
// the quoted total.
func assertQuoteLinesSumToTotal(t *testing.T, quote api.BillingQuote) {
	t.Helper()
	sum := int64(0)
	for i := range quote.Lines {
		sum += quote.Lines[i].Microcredits
	}
	if sum != quote.Microcredits {
		t.Fatalf("quote lines sum to %d, total is %d", sum, quote.Microcredits)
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
	fake     *memory
	quoter   api.Quoter
	orders   api.OrderManager
	recovery api.RecoveryDecision
	wallet   api.Wallet
	reverser api.Reverser
	admin    api.BillingAdminRead
	accounts api.AdminAccountsReader
	overview api.BillingAdminOverviewReader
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
		recovery, ok := asAny.(api.RecoveryDecision)
		if !ok {
			t.Fatalf("%T does not implement api.RecoveryDecision", built)
		}
		wallet, ok := asAny.(api.Wallet)
		if !ok {
			t.Fatalf("%T does not implement api.Wallet", built)
		}
		reverser, ok := asAny.(api.Reverser)
		if !ok {
			t.Fatalf("%T does not implement api.Reverser", built)
		}
		admin, ok := asAny.(api.BillingAdminRead)
		if !ok {
			t.Fatalf("%T does not implement api.BillingAdminRead", built)
		}
		accounts, ok := asAny.(api.AdminAccountsReader)
		if !ok {
			t.Fatalf("%T does not implement api.AdminAccountsReader", built)
		}
		overview, ok := asAny.(api.BillingAdminOverviewReader)
		if !ok {
			t.Fatalf("%T does not implement api.BillingAdminOverviewReader", built)
		}
		return &bundle{fake: fake, quoter: quoter, orders: orders, recovery: recovery, wallet: wallet, reverser: reverser, admin: admin, accounts: accounts, overview: overview}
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
		if quote.Microcredits != want {
			t.Fatalf("quote = %s, want %s", fmtInt(quote.Microcredits), fmtInt(want))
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
		if want := bigOf(405504); quote.Microcredits != want {
			t.Fatalf("quote = %s, want %s", fmtInt(quote.Microcredits), fmtInt(want))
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
		if quote.Microcredits != want {
			t.Fatalf("quote = %s, want %s", fmtInt(quote.Microcredits), fmtInt(want))
		}
		if quote.Capability != "image" || quote.BillingMode != "fixed" || quote.Quantity != 3 || quote.OutputTokens != 0 {
			t.Fatalf("quote header = %+v", quote)
		}
		if quote.UnitPriceMicrocredits != 250_000 || quote.MultiplierBPS != 9000 {
			t.Fatalf("quote price snapshot = %+v", quote)
		}
		if quote.PriceCurrency != "CNY" || quote.CurrencyRateMicrocredits != 140_000 {
			t.Fatalf("quote currency snapshot = %q / %s", quote.PriceCurrency, fmtInt(quote.CurrencyRateMicrocredits))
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
		if defaulted.BillingMode != "fixed" || defaulted.Quantity != 2 || defaulted.Microcredits != 200 {
			t.Fatalf("defaulted image quote = %+v", defaulted)
		}
		aliased, err := b.quoter.Quote(ctx, api.QuoteRequest{
			Capability: "image", BillingMode: "fixed_request", ImageCount: 2, UnitPriceMicrocredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("alias quote: %v", err)
		}
		if aliased.BillingMode != "fixed" || aliased.Quantity != 2 || aliased.Microcredits != 200 {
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
		if video.Microcredits != want {
			t.Fatalf("video quote = %s, want %s", fmtInt(video.Microcredits), fmtInt(want))
		}
		if video.Capability != "video" || video.BillingMode != "per_second" || video.Quantity != 3 || video.OutputTokens != 0 {
			t.Fatalf("video quote header = %+v", video)
		}
		if video.UnitPriceMicrocredits != 1000 || video.MultiplierBPS != 9500 {
			t.Fatalf("video price snapshot = %+v", video)
		}
		if video.PriceCurrency != "USD" || video.CurrencyRateMicrocredits != 700_000 {
			t.Fatalf("video currency snapshot = %q / %s", video.PriceCurrency, fmtInt(video.CurrencyRateMicrocredits))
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
		if audio.BillingMode != "per_second" || audio.Quantity != 4 || audio.Microcredits != 2000 {
			t.Fatalf("audio per_second quote = %+v", audio)
		}
		if audio.PriceCurrency != "CNY" || audio.CurrencyRateMicrocredits != 140_000 {
			t.Fatalf("audio currency snapshot = %q / %s", audio.PriceCurrency, fmtInt(audio.CurrencyRateMicrocredits))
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
		if account.AvailableMicrocredits != 600 || account.ReservedMicrocredits != 400 {
			t.Fatalf("account after reserve = %s/%s",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		// Token usage: 250 output tokens at 1 microcredit each = actual 250.
		// The 150 difference to the 400 hold is refunded inside Settle and the
		// order stays settled, so the final balance is 750 available / 0 held.
		settled, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 250})
		if err != nil {
			t.Fatalf("settle: %v", err)
		}
		if settled.Status != "settled" || settled.ActualMicrocredits != 250 || settled.RefundedMicrocredits != 150 {
			t.Fatalf("settled order = %+v, want settled at 250 with 150 refunded", settled)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 750 || account.ReservedMicrocredits != 0 {
			t.Fatalf("account after settle = %s/%s",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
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
			if _, _, err := b.fake.Apply(ctx, entry, bigOf(10), 0); err != nil {
				t.Fatalf("seed %s: %v", entryType, err)
			}
		}
		if _, _, err := b.fake.Apply(ctx, api.LedgerEntry{ID: "hold", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "seed:hold", AmountMicrocredits: bigOf(5)}, bigOf(-5), bigOf(5)); err != nil {
			t.Fatalf("seed hold: %v", err)
		}
		if _, _, err := b.fake.Apply(ctx, api.LedgerEntry{ID: "expense", UserID: "u1", EntryType: "order_settle", ReferenceKey: "seed:settle"}, 0, bigOf(-5)); err != nil {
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

	t.Run("reversal_deducts_a_paid_topup_once", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1_000_000), "seed"); err != nil {
			t.Fatalf("seed grant: %v", err)
		}
		req := api.ReversalEntry{
			UserID:             "u1",
			OrderID:            "ord-1",
			ReferenceKey:       "payment_reversal:ord-1",
			ActorUserID:        "payment",
			Reason:             "refund after canceled order",
			AmountMicrocredits: bigOf(300_000),
		}
		first, err := b.reverser.ReverseCredits(ctx, req)
		if err != nil {
			t.Fatalf("reversal: %v", err)
		}
		if first.AlreadyReversed {
			t.Fatal("first reversal must apply")
		}
		if first.AvailableMicrocredits != 700_000 {
			t.Fatalf("available = %d, want 700000", first.AvailableMicrocredits)
		}
		audit := b.fake.audit.Entries()
		if len(audit) != 2 {
			t.Fatalf("audit entries = %d, want 2 (seed grant + reversal)", len(audit))
		}
		reversalAudit := audit[1]
		if reversalAudit.Action != api.AuditActionTopupReversal || reversalAudit.TargetType != "billing_user" ||
			reversalAudit.TargetID != "u1" || reversalAudit.ActorUserID != "payment" {
			t.Fatalf("reversal audit = %+v", reversalAudit)
		}
		second, err := b.reverser.ReverseCredits(ctx, req)
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if !second.AlreadyReversed {
			t.Fatal("replay must report already reversed")
		}
		if len(b.fake.audit.Entries()) != 2 {
			t.Fatalf("audit entries = %d, want 2 after replay", len(b.fake.audit.Entries()))
		}
		entries, total, err := b.wallet.Ledger(ctx, "u1", api.EntryTypePaymentTopupReversal, 100, 0)
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		if total != 1 || len(entries) != 1 {
			t.Fatalf("reversal rows = %d, want 1", total)
		}
	})

	t.Run("reversal_conflicts_on_a_different_body", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1_000_000), "seed"); err != nil {
			t.Fatalf("seed grant: %v", err)
		}
		first := api.ReversalEntry{
			UserID: "u1", OrderID: "ord-1", ReferenceKey: "payment_reversal:ord-1",
			ActorUserID: "payment", Reason: "refund", AmountMicrocredits: bigOf(300_000),
		}
		if _, err := b.reverser.ReverseCredits(ctx, first); err != nil {
			t.Fatalf("first reversal: %v", err)
		}
		conflict := first
		conflict.AmountMicrocredits = bigOf(200_000)
		if _, err := b.reverser.ReverseCredits(ctx, conflict); !errors.Is(err, api.ErrReferenceKeyConflict) {
			t.Fatalf("conflict = %v, want ErrReferenceKeyConflict", err)
		}
		entries, total, err := b.wallet.Ledger(ctx, "u1", api.EntryTypePaymentTopupReversal, 100, 0)
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		if total != 1 || len(entries) != 1 {
			t.Fatalf("reversal rows = %d, want 1", total)
		}
	})

	t.Run("reversal_insufficient_balance_refuses_without_residue", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(100), "seed"); err != nil {
			t.Fatalf("seed grant: %v", err)
		}
		seedAudit := len(b.fake.audit.Entries())
		req := api.ReversalEntry{
			UserID: "u1", OrderID: "ord-1", ReferenceKey: "payment_reversal:ord-1",
			ActorUserID: "payment", Reason: "refund", AmountMicrocredits: bigOf(101),
		}
		if _, err := b.reverser.ReverseCredits(ctx, req); !errors.Is(err, api.ErrInsufficientCredits) {
			t.Fatalf("err = %v, want ErrInsufficientCredits", err)
		}
		if len(b.fake.audit.Entries()) != seedAudit {
			t.Fatalf("audit entries = %d, want %d (no audit on refused reversal)", len(b.fake.audit.Entries()), seedAudit)
		}
		_, total, err := b.wallet.Ledger(ctx, "u1", api.EntryTypePaymentTopupReversal, 100, 0)
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		if total != 0 {
			t.Fatalf("reversal rows = %d, want 0", total)
		}
		account, err := b.wallet.Account(ctx, "u1")
		if err != nil {
			t.Fatalf("account: %v", err)
		}
		if account.AvailableMicrocredits != 100 {
			t.Fatalf("available = %d, want 100", account.AvailableMicrocredits)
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
		if order.CurrencyRateMicrocredits != 720_000 {
			t.Fatalf("currency rate = %s", fmtInt(order.CurrencyRateMicrocredits))
		}
		if order.VideoFormulaTokens != 123 || order.ReferenceVideoDurationMillis != 5000 || order.ReferenceVideoPixels != 921600 {
			t.Fatalf("video reference = %d/%d/%d", order.VideoFormulaTokens, order.ReferenceVideoDurationMillis, order.ReferenceVideoPixels)
		}
		if order.InputTokenPriceMicrocredits != 10 || order.OutputTokenPriceMicrocredits != 30 ||
			order.CachedTokenPriceMicrocredits != 3 || order.CacheWriteTokenPriceMicrocredits != 7 ||
			order.UnitPriceMicrocredits != 9 {
			t.Fatalf("price snapshot = %d/%d/%d/%d/%d",
				order.InputTokenPriceMicrocredits, order.OutputTokenPriceMicrocredits,
				order.CachedTokenPriceMicrocredits, order.CacheWriteTokenPriceMicrocredits,
				order.UnitPriceMicrocredits)
		}
		if order.ReservedMicrocredits != 400 || order.ChargeLimitMicrocredits != 300 || order.MultiplierBPS != 12000 {
			t.Fatalf("amount snapshot = %s/%s/%d", fmtInt(order.ReservedMicrocredits), fmtInt(order.ChargeLimitMicrocredits), order.MultiplierBPS)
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
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 300 {
			t.Fatalf("refused supplement moved the balance: %s/%s",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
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
		if refunded.Status != "refunded" || refunded.RefundedMicrocredits != 300 || refunded.RefundIdempotencyKey != "k-full" {
			t.Fatalf("refunded = %+v, want refunded at 300 with key k-full", refunded)
		}
		// The same key and amount replay the stored row without a second move.
		replay, err := b.orders.Refund(ctx, order.ID, bigOf(300), "admin", "release", "k-full")
		if err != nil || replay.Status != "refunded" || replay.RefundedMicrocredits != 300 {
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
		if account.AvailableMicrocredits != 1000 || account.ReservedMicrocredits != 0 {
			t.Fatalf("account after whole refund = %s/%s, want 1000/0",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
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
		if settled.ActualMicrocredits != 200 || settled.RefundedMicrocredits != 100 {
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
		if current.Status != "settled" || current.ActualMicrocredits != 200 ||
			current.RefundedMicrocredits != 100 || current.RefundIdempotencyKey != "" {
			t.Fatalf("settled order changed by late refunds: %+v", current)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 800 || account.ReservedMicrocredits != 0 {
			t.Fatalf("account after settle and refused refunds = %s/%s, want 800/0",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		if _, total, _ := b.wallet.Ledger(ctx, "u1", "", 100, 0); total != 4 {
			t.Fatalf("ledger total after settle and refused refunds = %d, want 4", total)
		}
	})

	t.Run("settle_records_actual_quantity_and_rejects_negative", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "actual-qty", Microcredits: bigOf(300),
			OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		settled, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 200, Quantity: 2})
		if err != nil {
			t.Fatalf("settle: %v", err)
		}
		if settled.ActualQuantity != 2 {
			t.Fatalf("ActualQuantity = %d, want 2", settled.ActualQuantity)
		}
		if settled.Quantity != 0 {
			t.Fatalf("Quantity = %d, want reserve-frozen 0", settled.Quantity)
		}
		read, err := b.orders.Order(ctx, order.ID)
		if err != nil {
			t.Fatalf("order read: %v", err)
		}
		if read.ActualQuantity != 2 {
			t.Fatalf("read ActualQuantity = %d, want 2", read.ActualQuantity)
		}

		// Idempotent replay keeps the recorded actual quantity.
		replay, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 200, Quantity: 2})
		if err != nil {
			t.Fatalf("replay settle: %v", err)
		}
		if replay.ActualQuantity != 2 {
			t.Fatalf("replay ActualQuantity = %d, want 2", replay.ActualQuantity)
		}

		// A negative reported quantity is refused as invalid on a fresh order.
		other, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "actual-qty-neg", Microcredits: bigOf(300),
			OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve other: %v", err)
		}
		if _, err := b.orders.Settle(ctx, api.SettleRequest{OrderID: other.ID, OutputTokens: 200, Quantity: -1}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("negative quantity err = %v, want ErrInvalidRequest", err)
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
		if read.ReservedMicrocredits != 400 || read.ActualMicrocredits != 0 ||
			read.RefundedMicrocredits != 0 || !read.ChargeLimitSet || read.ChargeLimitMicrocredits != 300 ||
			!read.UsageAvailable || read.BillingMode != "token" || read.PriceTierID != "tier-7" ||
			read.OutputTokenPriceMicrocredits != 30 || read.UnitPriceMicrocredits != 9 {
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
		if restored.Status != "settled" || restored.ActualMicrocredits != 200 ||
			restored.RefundedMicrocredits != 300 || !restored.UsageAvailable ||
			restored.RefundIdempotencyKey != "" || !restored.RefundedAt.IsZero() || restored.OutputTokens != 300 {
			t.Fatalf("restored = %+v, want settled 200 / refunded 300 / usage true / key cleared", restored)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 800 || account.ReservedMicrocredits != 0 {
			t.Fatalf("account after restore = %s/%s, want 800/0",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		entries, _, _ := b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		if len(entries) != 1 || entries[0].ReferenceKey != "order:"+order.ID+":restore" || entries[0].AmountMicrocredits != 200 {
			t.Fatalf("restore ledger = %+v, want one order_settle row at order:<id>:restore", entries)
		}
		// Replay returns the stored settled row and moves nothing.
		replay, err := b.orders.Restore(ctx, "admin", api.SettleRequest{OrderID: order.ID, OutputTokens: 999})
		if err != nil || replay.Status != "settled" || replay.ActualMicrocredits != 200 || replay.OutputTokens != 300 {
			t.Fatalf("restore replay = %+v, %v", replay, err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 800 || account.ReservedMicrocredits != 0 {
			t.Fatalf("restore replay moved the balance: %s/%s",
				fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
	})

	t.Run("restore_charge_and_waive_are_idempotent_and_balance_conserving", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "rc", Microcredits: bigOf(500),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.Refund(ctx, order.ID, bigOf(500), "admin", "whole", "k-rc"); err != nil {
			t.Fatalf("refund: %v", err)
		}

		// Restore-charge: the declared 300 is charged directly from available.
		charged, err := b.orders.AdminRestoreCharge(ctx, "admin", order.ID, bigOf(300), "close out")
		if err != nil {
			t.Fatalf("restore-charge: %v", err)
		}
		if charged.Status != "settled" || charged.ActualMicrocredits != 300 || charged.UsageAvailable {
			t.Fatalf("charged = %+v, want settled 300 / usage untrusted", charged)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("after charge = %s/%s, want 700/0", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		entries, _, _ := b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		if len(entries) != 1 || entries[0].ReferenceKey != "order:"+order.ID+":restore-charge" ||
			entries[0].AmountMicrocredits != 300 {
			t.Fatalf("restore-charge ledger = %+v, want one settle row at order:<id>:restore-charge", entries)
		}
		// Replay returns the stored settled row and moves nothing.
		if _, err := b.orders.AdminRestoreCharge(ctx, "admin", order.ID, bigOf(300), "close out"); err != nil {
			t.Fatalf("restore-charge replay: %v", err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("restore-charge replay moved the balance: %s/%s", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}

		// A second refunded order is waived: no ledger movement, terminal waived.
		order2, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "wv", Microcredits: bigOf(400),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve2: %v", err)
		}
		if _, err := b.orders.Refund(ctx, order2.ID, bigOf(400), "admin", "whole", "k-wv"); err != nil {
			t.Fatalf("refund2: %v", err)
		}
		waived, err := b.orders.AdminWaive(ctx, "admin", order2.ID, "forgive")
		if err != nil {
			t.Fatalf("waive: %v", err)
		}
		if waived.Status != "waived" {
			t.Fatalf("waived = %+v, want terminal waived", waived)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("after waive = %s/%s, want 700/0", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		if _, err := b.orders.AdminWaive(ctx, "admin", order2.ID, "forgive"); err != nil {
			t.Fatalf("waive replay: %v", err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("waive replay moved the balance: %s/%s", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
	})

	t.Run("recovery_decision_by_reference_is_idempotent_and_status_gated", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(1000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}

		// restore-charge path: a refunded order is charged directly from available.
		rc, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "rc-ref", Microcredits: bigOf(500),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := b.orders.Refund(ctx, rc.ID, bigOf(500), "admin", "whole", "k-rc-ref"); err != nil {
			t.Fatalf("refund: %v", err)
		}

		charged, err := b.recovery.RestoreChargeByReference(ctx, "admin", rc.ID, bigOf(300), "close out", "rec-rc")
		if err != nil {
			t.Fatalf("restore-charge: %v", err)
		}
		if charged.Status != "settled" || charged.ActualMicrocredits != 300 || charged.UsageAvailable {
			t.Fatalf("charged = %+v, want settled 300 / usage untrusted", charged)
		}
		account, _ := b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("after charge = %s/%s, want 700/0", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		entries, _, _ := b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		if len(entries) != 1 || entries[0].ReferenceKey != "order:"+rc.ID+":restore-charge:rec-rc" ||
			entries[0].AmountMicrocredits != 300 {
			t.Fatalf("restore-charge ledger = %+v, want one settle row at order:<id>:restore-charge:rec-rc", entries)
		}

		// ① Same referenceKey replay: returns the stored settled snapshot, no second
		//   row, balance unchanged.
		replay, err := b.recovery.RestoreChargeByReference(ctx, "admin", rc.ID, bigOf(300), "close out", "rec-rc")
		if err != nil {
			t.Fatalf("restore-charge replay: %v", err)
		}
		if replay.Status != "settled" || replay.ActualMicrocredits != 300 {
			t.Fatalf("replay = %+v, want the stored settled snapshot", replay)
		}
		entries, _, _ = b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		account, _ = b.wallet.Account(ctx, "u1")
		if len(entries) != 1 || account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("same-key replay moved ledger/balance: rows=%d balance=%s/%s",
				len(entries), fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}

		// ② A different referenceKey on the already-settled order: the order status gate
		//   returns the stored snapshot again. Billing does not persist the decision key
		//   (H-USER-03 keeps 00089 as no new column), so reusing a recovered decision
		//   fingerprint is owned by the task recovery record; the status gate plus the
		//   ledger unique reference are the billing-side backstop. No second row, balance
		//   conserved.
		if _, err := b.recovery.RestoreChargeByReference(ctx, "admin", rc.ID, bigOf(300), "close out", "rec-rc-other"); err != nil {
			t.Fatalf("restore-charge different-key replay: %v", err)
		}
		entries, _, _ = b.wallet.Ledger(ctx, "u1", "order_settle", 10, 0)
		account, _ = b.wallet.Account(ctx, "u1")
		if len(entries) != 1 || account.AvailableMicrocredits != 700 {
			t.Fatalf("different-key replay moved ledger/balance: rows=%d balance=%s",
				len(entries), fmtInt(account.AvailableMicrocredits))
		}

		// waive path: a refunded order moves to the terminal waived status, no ledger row.
		wv, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "wv-ref", Microcredits: bigOf(400),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve2: %v", err)
		}
		if _, err := b.orders.Refund(ctx, wv.ID, bigOf(400), "admin", "whole", "k-wv-ref"); err != nil {
			t.Fatalf("refund2: %v", err)
		}
		waived, err := b.recovery.WaiveByReference(ctx, "admin", wv.ID, "forgive", "rec-wv")
		if err != nil {
			t.Fatalf("waive: %v", err)
		}
		if waived.Status != "waived" {
			t.Fatalf("waived = %+v, want terminal waived", waived)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("after waive = %s/%s, want 700/0", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}

		// ① Same referenceKey replay: idempotent, still no ledger movement.
		if _, err := b.recovery.WaiveByReference(ctx, "admin", wv.ID, "forgive", "rec-wv"); err != nil {
			t.Fatalf("waive replay: %v", err)
		}
		account, _ = b.wallet.Account(ctx, "u1")
		if account.AvailableMicrocredits != 700 || account.ReservedMicrocredits != 0 {
			t.Fatalf("waive replay moved the balance: %s/%s", fmtInt(account.AvailableMicrocredits), fmtInt(account.ReservedMicrocredits))
		}
		// ② Different key on the already-waived order: the status gate returns the stored snapshot.
		if _, err := b.recovery.WaiveByReference(ctx, "admin", wv.ID, "forgive", "rec-wv-other"); err != nil {
			t.Fatalf("waive different-key replay: %v", err)
		}

		// ③ Status gate: a decision on a non-refunded order is refused with
		//    ErrIllegalTransition. The restored order is settled and cannot be waived;
		//    the waived order cannot be restore-charged. The status gate and the ledger
		//    unique key live inside billing; the task seam only passes the referenceKey.
		if _, err := b.recovery.WaiveByReference(ctx, "admin", rc.ID, "forgive", "rec-wv-2"); !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("waive settled order = %v, want ErrIllegalTransition", err)
		}
		if _, err := b.recovery.RestoreChargeByReference(ctx, "admin", wv.ID, bigOf(100), "close", "rec-rc-2"); !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("restore-charge waived order = %v, want ErrIllegalTransition", err)
		}

		// Validation before the state gate: blank reason / referenceKey are ErrInvalidRequest.
		if _, err := b.recovery.RestoreChargeByReference(ctx, "admin", wv.ID, bigOf(100), "  ", "rec-x"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank restore reason = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.recovery.RestoreChargeByReference(ctx, "admin", wv.ID, bigOf(100), "close", "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank restore referenceKey = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.recovery.WaiveByReference(ctx, "admin", wv.ID, "  ", "rec-x"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank waive reason = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.recovery.WaiveByReference(ctx, "admin", wv.ID, "forgive", "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank waive referenceKey = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("grant_memo_resolve_note_and_recovery_reason_are_required", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(100), "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank grant memo = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.orders.AdminResolve(ctx, "admin", "missing", "settle", bigOf(100), "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank resolve note = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.orders.AdminRestoreCharge(ctx, "admin", "missing", bigOf(100), "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank restore-charge reason = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.orders.AdminWaive(ctx, "admin", "missing", "  "); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank waive reason = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.orders.AdminRestoreCharge(ctx, "admin", "missing", bigOf(0), "close"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("non-positive restore-charge amount = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("redeem_is_a_single_use_code", func(t *testing.T) {
		b := setup(t)
		batch, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 2, "launch", time.Time{})
		if err != nil {
			t.Fatalf("batch: %v", err)
		}
		if len(batch.Codes) != 2 || len(batch.Codes[0]) != 32 {
			t.Fatalf("batch codes = %+v", batch.Codes)
		}
		if !batch.ExpiresAt.IsZero() {
			t.Fatalf("batch without expires_at = %v, want zero", batch.ExpiresAt)
		}
		account, err := b.wallet.Redeem(ctx, "u1", batch.Codes[0], "127.0.0.1")
		if err != nil {
			t.Fatalf("redeem: %v", err)
		}
		if account.AvailableMicrocredits != 250 {
			t.Fatalf("redeemed = %s", fmtInt(account.AvailableMicrocredits))
		}
		if _, err := b.wallet.Redeem(ctx, "u2", batch.Codes[0], "127.0.0.1"); err == nil {
			t.Fatal("the same code was redeemed twice")
		}
	})
	t.Run("redeem_expiry_and_masked_detail", func(t *testing.T) {
		b := setup(t)
		now := b.fake.now
		expiresAt := now.Add(time.Hour)
		if _, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 1, "expired", now); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("create with expires_at == now: want ErrInvalidRequest, got %v", err)
		}
		if _, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 1, "expired", now.Add(-time.Minute)); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("create with past expires_at: want ErrInvalidRequest, got %v", err)
		}
		batch, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 2, "timed", expiresAt)
		if err != nil {
			t.Fatalf("timed batch: %v", err)
		}
		if !batch.ExpiresAt.Equal(expiresAt) {
			t.Fatalf("batch ExpiresAt = %v, want %v", batch.ExpiresAt, expiresAt)
		}
		codes, err := b.admin.ListRedeemCodes(ctx, batch.ID, api.RedeemCodeQuery{})
		if err != nil || len(codes.Codes) != 2 {
			t.Fatalf("batch codes = %+v err %v", codes, err)
		}
		expectedSuffixes := map[string]bool{}
		for _, plain := range batch.Codes {
			expectedSuffixes[plain[len(plain)-6:]] = true
		}
		for _, item := range codes.Codes {
			if len(item.CodeSuffix) != 6 || !expectedSuffixes[item.CodeSuffix] {
				t.Fatalf("code suffix = %q, want the 6-character tail of a generated code", item.CodeSuffix)
			}
			if !item.ExpiresAt.Equal(expiresAt) {
				t.Fatalf("code ExpiresAt = %v, want %v", item.ExpiresAt, expiresAt)
			}
			if item.CodeSuffix == batch.Codes[0] || item.CodeSuffix == batch.Codes[1] {
				t.Fatalf("admin detail echoed a full code: %q", item.CodeSuffix)
			}
		}

		// Move the injected clock past the expiry: the claim must be refused with
		// the classified expiry error and must not move the balance.
		b.fake.now = expiresAt.Add(time.Second)
		if _, err := b.wallet.Redeem(ctx, "u1", batch.Codes[0], "127.0.0.1"); !errors.Is(err, api.ErrRedeemCodeExpired) {
			t.Fatalf("expired redeem = %v, want ErrRedeemCodeExpired", err)
		}
		account, err := b.wallet.Account(ctx, "u1")
		if err != nil || account.AvailableMicrocredits != 0 {
			t.Fatalf("expired claim moved the balance: %+v err %v", account, err)
		}

		// A batch created without an expiry stays claimable even after the clock
		// passes whatever instant the timed batch used.
		forever, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(80), 1, "forever", time.Time{})
		if err != nil {
			t.Fatalf("no-expiry batch: %v", err)
		}
		if !forever.ExpiresAt.IsZero() {
			t.Fatalf("no-expiry batch ExpiresAt = %v, want zero", forever.ExpiresAt)
		}
		if _, err := b.wallet.Redeem(ctx, "u1", forever.Codes[0], "127.0.0.1"); err != nil {
			t.Fatalf("no-expiry redeem: %v", err)
		}
		account, err = b.wallet.Account(ctx, "u1")
		if err != nil || account.AvailableMicrocredits != 80 {
			t.Fatalf("account after no-expiry redeem = %+v err %v", account, err)
		}
	})
	t.Run("ledger_page_is_bounded", func(t *testing.T) {
		b := setup(t)
		if _, _, err := b.wallet.Ledger(ctx, "u1", "", 101, 0); !errors.Is(err, api.ErrLimitExceeded) {
			t.Fatalf("want ErrLimitExceeded, got %v", err)
		}
	})

	t.Run("overview_total_sums_available_balance_excluding_reserved", func(t *testing.T) {
		b := setup(t)
		// An empty account set yields zero rather than a fabricated balance.
		if total, err := b.overview.TotalAvailableMicrocredits(ctx); err != nil || total != 0 {
			t.Fatalf("empty total = %s err %v, want zero", fmtInt(total), err)
		}
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(500), "seed:u1"); err != nil {
			t.Fatalf("grant u1: %v", err)
		}
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u2", bigOf(300), "seed:u2"); err != nil {
			t.Fatalf("grant u2: %v", err)
		}
		// A reserve on u1 moves credits to reserved; it must not count toward
		// the available-balance total.
		if _, _, err := b.fake.Apply(ctx, api.LedgerEntry{ID: "hold", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "seed:hold", AmountMicrocredits: bigOf(120)}, bigOf(-120), bigOf(120)); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		total, err := b.overview.TotalAvailableMicrocredits(ctx)
		if err != nil {
			t.Fatalf("overview total: %v", err)
		}
		// u1 available 500-120=380, u2 available 300 → 680; the 120 reserved is excluded.
		want := bigOf(680)
		if total != want {
			t.Fatalf("overview total = %s, want 680", fmtInt(total))
		}
	})

	t.Run("admin_read_pages_ledger_and_redeem_codes", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(500), "seed"); err != nil {
			t.Fatalf("grant u1: %v", err)
		}
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u2", bigOf(300), "seed"); err != nil {
			t.Fatalf("grant u2: %v", err)
		}
		all, err := b.admin.AdminLedger(ctx, api.LedgerQuery{})
		if err != nil || all.Total != 2 || len(all.Entries) != 2 || all.Page != 1 || all.PageSize != api.DefaultPageSize {
			t.Fatalf("cross-user ledger = total %d len %d page %d/%d err %v", all.Total, len(all.Entries), all.Page, all.PageSize, err)
		}
		one, err := b.admin.AdminLedger(ctx, api.LedgerQuery{UserID: "u1", EntryType: "income", PageSize: 1})
		if err != nil || one.Total != 1 || len(one.Entries) != 1 || one.Entries[0].UserID != "u1" {
			t.Fatalf("filtered ledger = total %d entries %+v err %v", one.Total, one.Entries, err)
		}
		if _, err := b.admin.AdminLedger(ctx, api.LedgerQuery{From: "2026-13-01"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("bad date: want ErrInvalidRequest, got %v", err)
		}
		if _, err := b.admin.AdminLedger(ctx, api.LedgerQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("oversized page: want ErrInvalidRequest, got %v", err)
		}

		batch, err := b.wallet.CreateRedeemBatch(ctx, "admin", bigOf(250), 2, "launch", time.Time{})
		if err != nil {
			t.Fatalf("batch: %v", err)
		}
		if _, err := b.wallet.Redeem(ctx, "u1", batch.Codes[0], "127.0.0.1"); err != nil {
			t.Fatalf("redeem: %v", err)
		}
		active, err := b.admin.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchActive})
		if err != nil || active.Total != 1 || len(active.Batches) != 1 ||
			active.Batches[0].RedeemedCount != 1 || active.Batches[0].Status != api.RedeemBatchActive {
			t.Fatalf("active batches = %+v err %v", active, err)
		}
		redeemedPage, err := b.admin.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchRedeemed})
		if err != nil || redeemedPage.Total != 0 || len(redeemedPage.Batches) != 0 {
			t.Fatalf("redeemed batches before full claim = %+v err %v", redeemedPage, err)
		}
		codes, err := b.admin.ListRedeemCodes(ctx, batch.ID, api.RedeemCodeQuery{})
		if err != nil || codes.Total != 2 || len(codes.Codes) != 2 {
			t.Fatalf("batch codes = %+v err %v", codes, err)
		}
		claimed, err := b.admin.ListRedeemCodes(ctx, batch.ID, api.RedeemCodeQuery{Status: api.RedeemCodeRedeemed})
		if err != nil || claimed.Total != 1 || len(claimed.Codes) != 1 ||
			claimed.Codes[0].RedeemedBy != "u1" || claimed.Codes[0].Status != api.RedeemCodeRedeemed {
			t.Fatalf("claimed codes = %+v err %v", claimed, err)
		}
		unknown, err := b.admin.ListRedeemCodes(ctx, "missing-batch", api.RedeemCodeQuery{})
		if err != nil || unknown.Total != 0 || len(unknown.Codes) != 0 {
			t.Fatalf("unknown batch codes = %+v err %v", unknown, err)
		}
		if _, err := b.admin.ListRedeemCodes(ctx, batch.ID, api.RedeemCodeQuery{Status: "pending"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("bad code status: want ErrInvalidRequest, got %v", err)
		}

		if _, err := b.wallet.Redeem(ctx, "u2", batch.Codes[1], "127.0.0.1"); err != nil {
			t.Fatalf("second redeem: %v", err)
		}
		redeemedPage, err = b.admin.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchRedeemed})
		if err != nil || redeemedPage.Total != 1 || len(redeemedPage.Batches) != 1 ||
			redeemedPage.Batches[0].Status != api.RedeemBatchRedeemed || redeemedPage.Batches[0].RedeemedCount != 2 {
			t.Fatalf("redeemed batches = %+v err %v", redeemedPage, err)
		}
	})

	t.Run("orders_by_ids_returns_only_existing_orders", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		first, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "byid-1", Microcredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("reserve first: %v", err)
		}
		second, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "byid-2", Microcredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("reserve second: %v", err)
		}

		got, err := b.admin.OrdersByIDs(ctx, []string{first.ID, "missing-id", first.ID, "   ", second.ID})
		if err != nil {
			t.Fatalf("orders by ids: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("got %d orders, want 2 (existing only): %+v", len(got), got)
		}
		if got[0].ID != first.ID || got[1].ID != second.ID {
			t.Fatalf("alignment = %s/%s, want %s/%s", got[0].ID, got[1].ID, first.ID, second.ID)
		}
		// An unknown-only / blank-only list returns an empty slice, never
		// fabricated zero-value rows.
		none, err := b.admin.OrdersByIDs(ctx, []string{"", "  ", "missing-id"})
		if err != nil || len(none) != 0 {
			t.Fatalf("unknown-only = %+v err %v", none, err)
		}
	})

	t.Run("reserve_freezes_the_cost_snapshot", func(t *testing.T) {
		fake := newMemory()
		fake.cost = &api.CostSnapshot{
			InputTokenPriceMicrocredits:      bigPtr(4),
			OutputTokenPriceMicrocredits:     bigPtr(12),
			CachedTokenPriceMicrocredits:     bigPtr(2),
			CacheWriteTokenPriceMicrocredits: bigPtr(5),
			UnitPriceMicrocredits:            bigPtr(6),
			Currency:                         "USD",
			CurrencyRateMicrocredits:         bigPtr(700_000),
		}
		fake.costSource = fake
		built, err := newBilling(fake.deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asAny := any(built)
		wallet := asAny.(api.Wallet)
		orders := asAny.(api.OrderManager)
		if _, err := wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "video", IdempotencyKey: "cost-freeze",
			Microcredits: bigOf(400), BillingMode: "token",
			OutputTokenPriceMicrocredits: bigOf(30),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if !ptrEq(order.CostInputTokenPriceMicrocredits, 4) ||
			!ptrEq(order.CostOutputTokenPriceMicrocredits, 12) ||
			!ptrEq(order.CostCachedTokenPriceMicrocredits, 2) ||
			!ptrEq(order.CostCacheWriteTokenPriceMicrocredits, 5) ||
			!ptrEq(order.CostUnitPriceMicrocredits, 6) {
			t.Fatalf("cost snapshot prices = %+v", order)
		}
		if order.CostCurrency != "USD" || !ptrEq(order.CostCurrencyRateMicrocredits, 700_000) {
			t.Fatalf("cost currency = %q/%v", order.CostCurrency, order.CostCurrencyRateMicrocredits)
		}
		// Settlement carries the frozen cost snapshot over unchanged.
		settled, err := orders.Settle(ctx, api.SettleRequest{OrderID: order.ID, OutputTokens: 10})
		if err != nil {
			t.Fatalf("settle: %v", err)
		}
		if !ptrEq(settled.CostOutputTokenPriceMicrocredits, 12) || settled.CostCurrency != "USD" {
			t.Fatalf("settle rewrote the cost snapshot: %+v", settled)
		}
	})

	t.Run("reserve_leaves_cost_unknown_without_a_cost_source", func(t *testing.T) {
		b := setup(t)
		if _, err := b.wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		order, err := b.orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "cost-unknown", Microcredits: bigOf(100),
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.CostInputTokenPriceMicrocredits != nil || order.CostOutputTokenPriceMicrocredits != nil ||
			order.CostCachedTokenPriceMicrocredits != nil || order.CostCacheWriteTokenPriceMicrocredits != nil ||
			order.CostUnitPriceMicrocredits != nil || order.CostCurrencyRateMicrocredits != nil {
			t.Fatalf("unknown cost leaked a non-nil amount: %+v", order)
		}
		if order.CostCurrency != "" {
			t.Fatalf("unknown cost currency = %q, want empty", order.CostCurrency)
		}
	})

	t.Run("cost_source_failure_aborts_the_reserve", func(t *testing.T) {
		fake := newMemory()
		fake.costErr = errors.New("channel catalog unavailable")
		fake.costSource = fake
		built, err := newBilling(fake.deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asAny := any(built)
		wallet := asAny.(api.Wallet)
		orders := asAny.(api.OrderManager)
		if _, err := wallet.AdminGrant(ctx, "admin", "u1", bigOf(10_000), "seed"); err != nil {
			t.Fatalf("grant: %v", err)
		}
		_, err = orders.Reserve(ctx, api.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "cost-down", Microcredits: bigOf(100),
		})
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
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
		want := map[string]int{"Quoter": 1, "OrderManager": 17, "Wallet": 5, "BillingAdminRead": 6}
		for name, methods := range want {
			var got int
			switch name {
			case "Quoter":
				got = reflect.TypeOf((*api.Quoter)(nil)).Elem().NumMethod()
			case "OrderManager":
				got = reflect.TypeOf((*api.OrderManager)(nil)).Elem().NumMethod()
			case "Wallet":
				got = reflect.TypeOf((*api.Wallet)(nil)).Elem().NumMethod()
			case "BillingAdminRead":
				got = reflect.TypeOf((*api.BillingAdminRead)(nil)).Elem().NumMethod()
			}
			if got != methods {
				t.Fatalf("%s has %d methods, want %d", name, got, methods)
			}
		}

		// Redeem-code storage contract: the admin DTO carries the display
		// suffix + expiry and never a plaintext code; the create call accepts
		// the optional expiry; ClaimCode returns the hash/suffix claim.
		codeType := reflect.TypeOf(api.RedeemCode{})
		if _, ok := codeType.FieldByName("Code"); ok {
			t.Fatal("api.RedeemCode still exposes a plaintext Code field")
		}
		for _, field := range []string{"CodeSuffix", "ExpiresAt"} {
			if _, ok := codeType.FieldByName(field); !ok {
				t.Fatalf("api.RedeemCode is missing %s", field)
			}
		}
		if _, ok := reflect.TypeOf(api.RedeemBatch{}).FieldByName("ExpiresAt"); !ok {
			t.Fatal("api.RedeemBatch is missing ExpiresAt")
		}
		create, ok := reflect.TypeOf((*api.Wallet)(nil)).Elem().MethodByName("CreateRedeemBatch")
		if !ok {
			t.Fatal("api.Wallet is missing CreateRedeemBatch")
		}
		// receiver + actorUserID + amount + count + note + expiresAt
		if create.Type.NumIn() != 6 || create.Type.In(1) != reflect.TypeOf("") ||
			create.Type.In(5) != reflect.TypeOf(time.Time{}) {
			t.Fatalf("api.Wallet.CreateRedeemBatch signature = %v, want a trailing time.Time expiresAt", create.Type)
		}
		claim, ok := reflect.TypeOf((*api.Shop)(nil)).Elem().MethodByName("ClaimCode")
		if !ok {
			t.Fatal("api.Shop is missing ClaimCode")
		}
		if claim.Type.NumOut() != 2 || claim.Type.Out(0) != reflect.TypeOf(api.RedeemClaim{}) {
			t.Fatalf("api.Shop.ClaimCode returns %v, want (api.RedeemClaim, error)", claim.Type)
		}
		if _, ok := reflect.TypeOf(api.RedeemClaim{}).FieldByName("CodeHash"); !ok {
			t.Fatal("api.RedeemClaim is missing CodeHash")
		}
	})
}
