// Package contracttest runs the payment contract against any implementation. It
// depends only on api/ plus a zero-IO in-memory implementation of every port, so
// a consumer proves two things at once: the contract is implementable without a
// database handle, and the documented invariants hold: a top-up order replays
// idempotently, a paid callback credits exactly once, the durable inbox retries
// a failed delivery until it lands or exhausts, and the T+1 reconciliation
// report classifies matched and mismatched rows without an unsanitized CSV.
//
// Run is generic so the consumer can pass its own constructor directly
// (contracttest.Run(t, payment.New)) without naming api.Deps in its test file:
// ports declared in api/deps.go may only be referenced by assembly/, module.go
// and api/** (guard G3).
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	affiliateapi "bashart/backend/capability/affiliate/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/payment/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Memory is a zero-IO implementation of every payment port. The fact that it
// fits in one file is the evidence that api/ exposes ports, not a repository.
type Memory struct {
	mu        sync.Mutex
	now       time.Time
	seq       int
	products  map[string]api.Product
	orders    map[string]api.PaymentOrder
	orderKey  map[string]string
	inbox     map[string]inboxRow
	credits   map[string]billingapi.TopupEntry
	commits   []affiliateapi.CommissionForOrderRequest
	grants    map[string]storagequotaapi.IssueGrantRequest
	reclaims  map[string]api.StorageGrantReclaimRequest
	reversals map[string]billingapi.ReversalEntry
	reports   map[string]api.ReconcileReport
	runs      map[string]api.ReconciliationRun
	runItems  map[string][]api.ReconciliationItem

	// Channel management plane state.
	configs  map[string]api.ChannelConfigRecord
	settings api.PaymentSettings

	gateway *fakeGateway
	audit   *fakeAudit
	prober  *fakeProber
}

// inboxRow is the durable retry state of one notification inbox row. The
// Notification.Status field stays the provider's normalized callback status;
// the inbox state (processed / exhausted / attempts / next attempt) lives here.
type inboxRow struct {
	notification  api.Notification
	attempts      int
	nextAttemptAt time.Time
	lastError     string
	processed     bool
	exhausted     bool
}

// fakeGateway scripts the provider ABI seam: every call can be failed, and the
// parsed callback can be scripted or echoed as-is. queryOrder is the scripted
// answer of Query: nil means "the provider does not know this order", which is
// the zero PaymentOrder with no error. A non-nil queryErr is a transport
// failure the caller must treat as unavailable.
type fakeGateway struct {
	openErr     error
	parseErr    error
	scripted    *api.Notification
	settlements []api.PaymentOrder
	queryOrder  *api.PaymentOrder
	queryErr    error
	closeErr    error
	openCalls   int
	parseCalls  int
	queryCalls  int
	closeCalls  int
}

// fakeAudit is the governance sink of the in-memory bundle. It records the
// entries appended inside a write's transaction and can fail the append, which
// is how the contract suite proves a failed audit rolls the write back.
type fakeAudit struct {
	mu      sync.Mutex
	entries []auditmodel.Entry
	err     error
}

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, entry)
	return nil
}

// fakeProber scripts the injected connection-test seam. A nil pointer passed
// to deps means "no prober wired" and ProbeChannel fails closed.
type fakeProber struct {
	mu        sync.Mutex
	result    api.ChannelProbeResult
	err       error
	calls     int
	gotConfig map[string]string
}

func (p *fakeProber) Probe(_ context.Context, _ string, config map[string]string) (api.ChannelProbeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.gotConfig = appendStringMap(nil, config)
	return p.result, p.err
}

func appendStringMap(dst map[string]string, src map[string]string) map[string]string {
	if dst == nil {
		dst = map[string]string{}
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (a *fakeAudit) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.entries)
}

func (a *fakeAudit) last() auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.entries) == 0 {
		return auditmodel.Entry{}
	}
	return a.entries[len(a.entries)-1]
}

// memoryTx is the inert transaction view the in-memory ports hand to a
// governance callback: nothing is written through it, so it reports no rows
// instead of pretending to store an audit entry of its own.
type memoryTx struct{}

func (memoryTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }

func (memoryTx) Query(context.Context, string, ...any) (tx.Rows, error) { return emptyRows{}, nil }

type emptyRows struct{}

func (emptyRows) Next() bool        { return false }
func (emptyRows) Scan(...any) error { return nil }
func (emptyRows) Err() error        { return nil }
func (emptyRows) Close() error      { return nil }

// NewDeps returns a fresh zero-IO dependency set plus the memory backing it, so
// an integration test can inspect the recorded credits and commissions.
func NewDeps() (api.Deps, *Memory) {
	m := newMemory()
	return m.deps(), m
}

func newMemory() *Memory {
	return &Memory{
		now:       time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		products:  map[string]api.Product{},
		orders:    map[string]api.PaymentOrder{},
		orderKey:  map[string]string{},
		inbox:     map[string]inboxRow{},
		credits:   map[string]billingapi.TopupEntry{},
		grants:    map[string]storagequotaapi.IssueGrantRequest{},
		reclaims:  map[string]api.StorageGrantReclaimRequest{},
		reversals: map[string]billingapi.ReversalEntry{},
		reports:   map[string]api.ReconcileReport{},
		runs:      map[string]api.ReconciliationRun{},
		runItems:  map[string][]api.ReconciliationItem{},
		configs:   map[string]api.ChannelConfigRecord{},
		gateway:   &fakeGateway{},
		audit:     &fakeAudit{},
		prober:    &fakeProber{},
	}
}

func (m *Memory) deps() api.Deps {
	return api.Deps{
		Payments:              m,
		Shop:                  m,
		Gateway:               m.gateway,
		Patrol:                m,
		Creditor:              m,
		Commissions:           m,
		StorageGrant:          m,
		StorageGrantReclaimer: m,
		Reverser:              m,
		Audit:                 m.audit,
		ChannelConfigs:        m,
		ShopProductWrite:      m,
		Prober:                m.prober,
		CredentialKey:         []byte("0123456789abcdef0123456789abcdef"),
		Now:                   func() time.Time { return m.now },
		NewID:                 m.newID,
		Provider:              "testpay",
	}
}

func (m *Memory) newID() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", m.seq), nil
}

// CreditCount records how many ledger landings the creditor accepted; a repeat
// reference key never adds a second row.
func (m *Memory) CreditCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.credits)
}

// CommissionCount records how many commission requests the seam recorded.
func (m *Memory) CommissionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.commits)
}

// GrantCount records how many storage entitlements the grant seam accepted; a
// repeat reference key never adds a second row.
func (m *Memory) GrantCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.grants)
}

// GrantByReference returns the stored grant under the reference key, if any.
func (m *Memory) GrantByReference(referenceKey string) (storagequotaapi.IssueGrantRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	grant, ok := m.grants[referenceKey]
	return grant, ok
}

// seedProduct inserts one catalogue row. A credits product carries the credited
// microcredit value, its price in cents and a reserveable stock.
func (m *Memory) seedProduct(id string, stock int64, active bool, microcredits int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.products[id] = api.Product{
		ID:           id,
		Name:         id,
		Kind:         "credits",
		Microcredits: microcredits,
		PriceCents:   100,
		Currency:     "CNY",
		Stock:        stock,
		Active:       active,
	}
}

// seedOrder stores one checkout directly, bypassing the gateway. It returns the
// stored row so a callback can look it up by provider order id.
func (m *Memory) seedOrder(id, userID, productID, status string, createdAt time.Time) api.PaymentOrder {
	m.mu.Lock()
	defer m.mu.Unlock()
	order := api.PaymentOrder{
		ID:                   id,
		UserID:               userID,
		ProductID:            productID,
		Provider:             "testpay",
		ProviderOrderID:      "prov-" + id,
		AmountCents:          100,
		Currency:             "CNY",
		Status:               status,
		CreditedMicrocredits: 1000000,
		StockReserved:        status == "pending",
		CreatedAt:            createdAt,
		UpdatedAt:            createdAt,
	}
	m.orders[id] = order
	return order
}

// seedExportOrders stores count paid orders directly (bypassing stock) so the
// export row cap can be exercised cheaply; createdAt increases by one
// millisecond per row to keep the newest-first order deterministic.
func (m *Memory) seedExportOrders(prefix string, count int, base time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("%s-%05d", prefix, i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		m.orders[id] = api.PaymentOrder{
			ID: id, UserID: "export-user", ProductID: "credits-100", Provider: "testpay",
			ProviderOrderID: "prov-" + id, AmountCents: 100, Currency: "CNY", Status: "paid",
			CreditedMicrocredits: 1000000, CreatedAt: at, UpdatedAt: at,
		}
	}
}

// seedExportRuns stores count done run headers directly for the run export cap.
func (m *Memory) seedExportRuns(prefix string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("%s-%05d", prefix, i)
		day := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02")
		m.runs[day] = api.ReconciliationRun{ID: id, Day: day, Status: "done", Checked: 1, CreatedAt: m.now}
	}
}

// seedExportItems stores count item rows under one done run for the item export
// cap. The run header is stored too, so the run gate passes.
func (m *Memory) seedExportItems(runID string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs["1999-01-01"] = api.ReconciliationRun{ID: runID, Day: "1999-01-01", Status: "done", Checked: int64(count), CreatedAt: m.now}
	items := make([]api.ReconciliationItem, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, api.ReconciliationItem{
			ID: fmt.Sprintf("%s-%05d", runID, i), RunID: runID, PaymentOrderID: fmt.Sprintf("order-%05d", i),
			Kind: "matched", Detail: "100 cents", CreatedAt: m.now.Add(time.Duration(i) * time.Millisecond),
		})
	}
	m.runItems[runID] = items
}

// setRunStatus changes one stored run's status so the export's defensive
// non-done branch can be exercised; the model itself only writes "done".
func (m *Memory) setRunStatus(runID, status string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for day, run := range m.runs {
		if run.ID == runID {
			run.Status = status
			m.runs[day] = run
			return true
		}
	}
	return false
}

// orderKey names one checkout by (user_id, idempotency_key).
func orderKey(userID, idempotencyKey string) string { return userID + "\x00" + idempotencyKey }

// inboxKey names one inbox row by (provider, event id).
func inboxKey(provider, eventID string) string { return provider + "\x00" + eventID }

// ---- api.ShopProduct ----

func (m *Memory) Product(_ context.Context, productID string) (api.Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.products[productID], nil
}

// ListProducts mirrors the store's paged catalogue read: a literal keyword
// substring over id / name, an exact active flag when set, and a stable
// name-then-id order.
func (m *Memory) ListProducts(_ context.Context, query api.ProductQuery) (api.ProductPage, error) {
	page, pageSize, err := memoryPagination(query.Page, query.PageSize)
	if err != nil {
		return api.ProductPage{}, err
	}
	keyword := strings.TrimSpace(query.Keyword)
	m.mu.Lock()
	matched := make([]api.Product, 0, len(m.products))
	for _, product := range m.products {
		if query.Active != nil && product.Active != *query.Active {
			continue
		}
		if keyword != "" && !strings.Contains(product.ID, keyword) && !strings.Contains(product.Name, keyword) {
			continue
		}
		matched = append(matched, product)
	}
	m.mu.Unlock()
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Name == matched[j].Name {
			return matched[i].ID < matched[j].ID
		}
		return matched[i].Name < matched[j].Name
	})
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return api.ProductPage{Products: append([]api.Product(nil), matched[start:end]...), Total: total, Page: page, PageSize: pageSize}, nil
}

// ---- api.Payments ----

func (m *Memory) Create(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := orderKey(order.UserID, order.IdempotencyKey)
	if existingID, ok := m.orderKey[key]; ok {
		return m.orders[existingID], false, nil
	}
	product := m.products[order.ProductID]
	if product.Stock <= 0 {
		return api.PaymentOrder{}, false, api.ErrLimitExceeded
	}
	product.Stock--
	m.products[order.ProductID] = product
	order.StockReserved = true
	m.orderKey[key] = order.ID
	m.orders[order.ID] = order
	return order, true, nil
}

func (m *Memory) Find(_ context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, order := range m.orders {
		if order.Provider == provider && order.ProviderOrderID == providerOrderID {
			return order, nil
		}
	}
	return api.PaymentOrder{}, nil
}

func (m *Memory) FindByID(_ context.Context, orderID string) (api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.orders[orderID], nil
}

func (m *Memory) Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	return m.AdvanceThen(ctx, order, expectedStatus, nil)
}

// AdvanceThen applies the conditional write and then the governance callback.
// The write is undone when the callback fails, which is the in-memory analogue
// of the store's one transaction: a failed audit append leaves neither the new
// status nor the released stock behind.
func (m *Memory) AdvanceThen(_ context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	m.mu.Lock()
	previous, ok := m.orders[order.ID]
	if !ok {
		m.mu.Unlock()
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if previous.Status != expectedStatus {
		m.mu.Unlock()
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	// A paid/credited timestamp, once written, is never overwritten by a later
	// advance.
	if !previous.PaidAt.IsZero() {
		order.PaidAt = previous.PaidAt
	}
	if !previous.CreditedAt.IsZero() {
		order.CreditedAt = previous.CreditedAt
	}
	released := previous.StockReserved && !order.StockReserved
	if released {
		product := m.products[order.ProductID]
		product.Stock++
		m.products[order.ProductID] = product
	}
	m.orders[order.ID] = order
	m.mu.Unlock()

	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			m.orders[order.ID] = previous
			if released {
				product := m.products[order.ProductID]
				product.Stock--
				m.products[order.ProductID] = product
			}
			m.mu.Unlock()
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

// AdvanceRefunded closes a refunding order into the refunded terminal state in
// memory, applying the same conditional guard and same-transaction callback as
// the store. A failed callback restores the previous row and writes no terminal
// refund facts.
func (m *Memory) AdvanceRefunded(_ context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	m.mu.Lock()
	previous, ok := m.orders[order.ID]
	if !ok {
		m.mu.Unlock()
		return api.PaymentOrder{}, api.ErrNotFound
	}
	if previous.Status != expectedStatus {
		m.mu.Unlock()
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if !previous.PaidAt.IsZero() {
		order.PaidAt = previous.PaidAt
	}
	if !previous.CreditedAt.IsZero() {
		order.CreditedAt = previous.CreditedAt
	}
	if !previous.RefundedAt.IsZero() {
		order.RefundedAt = previous.RefundedAt
	}
	m.orders[order.ID] = order
	m.mu.Unlock()

	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			m.orders[order.ID] = previous
			m.mu.Unlock()
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

func (m *Memory) PaidOn(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.PaymentOrder, 0, len(m.orders))
	for _, order := range m.orders {
		if order.Status == "paid" {
			out = append(out, order)
		}
	}
	return out, nil
}

func (m *Memory) Expired(_ context.Context, before time.Time, limit int) ([]api.PaymentOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.PaymentOrder, 0)
	for _, order := range m.orders {
		if order.Status == "pending" && !order.CreatedAt.After(before) {
			out = append(out, order)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) NotificationAttempts(_ context.Context, provider, eventID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inbox[inboxKey(provider, eventID)].attempts, nil
}

func (m *Memory) RecordNotificationFailure(_ context.Context, _ string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := inboxKey(notification.Provider, notification.EventID)
	row := m.inbox[key]
	row.notification = notification
	row.attempts = attempts
	row.nextAttemptAt = nextAttemptAt
	row.lastError = lastError
	row.exhausted = nextAttemptAt.IsZero()
	row.notification.ReceivedAt = at
	m.inbox[key] = row
	return nil
}

func (m *Memory) DueNotifications(_ context.Context, now time.Time, limit int) ([]api.Notification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.Notification, 0)
	for _, row := range m.inbox {
		if row.processed || row.exhausted || row.nextAttemptAt.IsZero() || row.nextAttemptAt.After(now) {
			continue
		}
		notification := row.notification
		notification.Attempts = row.attempts
		notification.NextAttemptAt = row.nextAttemptAt
		notification.LastError = row.lastError
		out = append(out, notification)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) MarkNotificationProcessed(_ context.Context, provider, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := inboxKey(provider, eventID)
	row := m.inbox[key]
	row.processed = true
	m.inbox[key] = row
	return nil
}

// ---- administrator read queries (api.Payments query half) ----

// matchingOrders mirrors the store filters over the in-memory rows: exact
// status / provider, literal keyword substring, time_field range, newest first.
func (m *Memory) matchingOrders(query api.PaymentOrderQuery) ([]api.PaymentOrder, error) {
	field := query.TimeField
	if field == "" {
		field = "created"
	}
	if field != "created" && field != "paid" && field != "credited" {
		return nil, api.ErrInvalidRequest
	}
	from, to, err := memoryDateRange(query.From, query.To)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	matched := make([]api.PaymentOrder, 0)
	for _, order := range m.orders {
		if query.Status != "" && order.Status != query.Status {
			continue
		}
		if query.Provider != "" && order.Provider != query.Provider {
			continue
		}
		if query.Keyword != "" &&
			!strings.Contains(order.ID, query.Keyword) &&
			!strings.Contains(order.TradeNo, query.Keyword) &&
			!strings.Contains(order.ProviderOrderID, query.Keyword) &&
			!strings.Contains(order.UserID, query.Keyword) {
			continue
		}
		if from != "" || to != "" {
			var at time.Time
			switch field {
			case "paid":
				at = order.PaidAt
			case "credited":
				at = order.CreditedAt
			default:
				at = order.CreatedAt
			}
			day := at.UTC().Format("2006-01-02")
			if (from != "" && day < from) || (to != "" && day > to) {
				continue
			}
			if field != "created" && at.IsZero() {
				continue
			}
		}
		matched = append(matched, order)
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].ID > matched[j].ID
		}
		return matched[i].CreatedAt.After(matched[j].CreatedAt)
	})
	return matched, nil
}

// ListOrders mirrors the store filters over the in-memory rows.
func (m *Memory) ListOrders(_ context.Context, query api.PaymentOrderQuery) (api.PaymentOrderPage, error) {
	page, pageSize, err := memoryPagination(query.Page, query.PageSize)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	matched, err := m.matchingOrders(query)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return api.PaymentOrderPage{Orders: append([]api.PaymentOrder(nil), matched[start:end]...), Total: total, Page: page, PageSize: pageSize}, nil
}

// matchingReconciliations filters the stored runs newest day first.
func (m *Memory) matchingReconciliations(query api.ReconciliationQuery) ([]api.ReconciliationRun, error) {
	from, to, err := memoryDateRange(query.From, query.To)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	runs := make([]api.ReconciliationRun, 0, len(m.runs))
	for _, run := range m.runs {
		if query.Status != "" && run.Status != query.Status {
			continue
		}
		if query.Provider != "" && run.Provider != query.Provider {
			continue
		}
		if (from != "" && run.Day < from) || (to != "" && run.Day > to) {
			continue
		}
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].Day == runs[j].Day {
			return runs[i].ID > runs[j].ID
		}
		return runs[i].Day > runs[j].Day
	})
	return runs, nil
}

// ListReconciliations lists the stored runs newest day first.
func (m *Memory) ListReconciliations(_ context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	page, pageSize, err := memoryPagination(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	runs, err := m.matchingReconciliations(query)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	total := int64(len(runs))
	start := (page - 1) * pageSize
	if start > len(runs) {
		start = len(runs)
	}
	end := start + pageSize
	if end > len(runs) {
		end = len(runs)
	}
	return api.ReconciliationPage{Runs: append([]api.ReconciliationRun(nil), runs[start:end]...), Total: total, Page: page, PageSize: pageSize}, nil
}

// matchingItems filters the item rows of one run with an exact kind filter, in
// the stored run order.
func (m *Memory) matchingItems(query api.ReconciliationItemQuery) ([]api.ReconciliationItem, error) {
	if strings.TrimSpace(query.RunID) == "" {
		return nil, api.ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	matched := make([]api.ReconciliationItem, 0)
	for _, item := range m.runItems[query.RunID] {
		if query.Result != "" && item.Kind != query.Result {
			continue
		}
		matched = append(matched, item)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].ID < matched[j].ID
		}
		return matched[i].CreatedAt.Before(matched[j].CreatedAt)
	})
	return matched, nil
}

// ListReconciliationItems lists the item rows of one run with an exact kind
// filter.
func (m *Memory) ListReconciliationItems(_ context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	page, pageSize, err := memoryPagination(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	matched, err := m.matchingItems(query)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return api.ReconciliationItemPage{Items: append([]api.ReconciliationItem(nil), matched[start:end]...), Total: total, Page: page, PageSize: pageSize}, nil
}

// FindReconciliationRun resolves one run header by identity; a missing id is
// the zero ReconciliationRun.
func (m *Memory) FindReconciliationRun(_ context.Context, runID string) (api.ReconciliationRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, run := range m.runs {
		if run.ID == runID {
			return run, nil
		}
	}
	return api.ReconciliationRun{}, nil
}

// exportMemoryLimit bounds an in-memory export query like the store's LIMIT.
func exportMemoryLimit(limit int) int {
	if limit <= 0 {
		return api.MaxExportRows + 1
	}
	return limit
}

// ExportOrders mirrors the export read: the same filters as the list, no
// pagination and at most limit rows.
func (m *Memory) ExportOrders(_ context.Context, query api.PaymentOrderQuery, limit int) ([]api.PaymentOrder, error) {
	matched, err := m.matchingOrders(query)
	if err != nil {
		return nil, err
	}
	if limit = exportMemoryLimit(limit); len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, nil
}

// ExportReconciliations mirrors the export read for the run list.
func (m *Memory) ExportReconciliations(_ context.Context, query api.ReconciliationQuery, limit int) ([]api.ReconciliationRun, error) {
	matched, err := m.matchingReconciliations(query)
	if err != nil {
		return nil, err
	}
	if limit = exportMemoryLimit(limit); len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, nil
}

// ExportReconciliationItems mirrors the export read for the item rows.
func (m *Memory) ExportReconciliationItems(_ context.Context, query api.ReconciliationItemQuery, limit int) ([]api.ReconciliationItem, error) {
	matched, err := m.matchingItems(query)
	if err != nil {
		return nil, err
	}
	if limit = exportMemoryLimit(limit); len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, nil
}

func memoryPagination(page, pageSize int) (int, int, error) {
	if page < 0 {
		return 0, 0, api.ErrInvalidRequest
	}
	if page == 0 {
		page = 1
	}
	if pageSize < 0 || pageSize > api.MaxPageSize {
		return 0, 0, api.ErrInvalidRequest
	}
	if pageSize == 0 {
		pageSize = api.DefaultPageSize
	}
	return page, pageSize, nil
}

func memoryDateRange(from, to string) (string, string, error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	for _, day := range []string{from, to} {
		if day == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", day); err != nil {
			return "", "", api.ErrInvalidRequest
		}
	}
	if from != "" && to != "" && from > to {
		return "", "", api.ErrInvalidRequest
	}
	return from, to, nil
}

// OrderPrincipalByUserIDs aggregates the collected principal of paid orders by
// buyer, for the affiliate marketing projection.
func (m *Memory) OrderPrincipalByUserIDs(_ context.Context, userIDs []string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := make(map[string]bool, len(userIDs))
	for _, id := range userIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	out := make(map[string]int64, len(want))
	for _, order := range m.orders {
		if order.Status != "paid" || !want[order.UserID] {
			continue
		}
		out[order.UserID] += order.PaidCents
	}
	return out, nil
}

// OrderPrincipalByIDs returns the collected principal of paid orders keyed by
// order id, for the affiliate marketing projection.
func (m *Memory) OrderPrincipalByIDs(_ context.Context, orderIDs []string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := make(map[string]bool, len(orderIDs))
	for _, id := range orderIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	out := make(map[string]int64, len(want))
	for _, order := range m.orders {
		if order.Status != "paid" || !want[order.ID] {
			continue
		}
		out[order.ID] = order.PaidCents
	}
	return out, nil
}

// ---- api.Patrol ----

func (m *Memory) ActivePayments(_ context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, order := range m.orders {
		if order.UserID == userID && order.Status == "pending" {
			count++
		}
	}
	return count, nil
}

// reconciliationMemoryLease mirrors the store's 5-minute claim lease.
const reconciliationMemoryLease = 5 * time.Minute

// ClaimReconciliation takes the day's single run slot, mirroring the store: a
// fresh day inserts a running attempt; a done/failed/expired-lease day starts a
// new attempt that overwrites the previous batch; a live running lease refuses
// with ErrReconciliationRunning.
func (m *Memory) ClaimReconciliation(_ context.Context, day, provider, runID string) (api.ReconciliationClaim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.runs[day]
	if ok && existing.Status == api.ReconciliationStatusRunning && !leaseExpiredMemory(existing.LeaseExpiresAt, m.now) {
		return api.ReconciliationClaim{}, api.ErrReconciliationRunning
	}
	attempt := int64(1)
	if ok {
		attempt = existing.AttemptCount + 1
		delete(m.runItems, existing.ID)
	}
	run := api.ReconciliationRun{
		ID:             runID,
		Day:            day,
		Provider:       provider,
		Status:         api.ReconciliationStatusRunning,
		AttemptCount:   attempt,
		StartedAt:      m.now,
		LeaseExpiresAt: m.now.Add(reconciliationMemoryLease),
	}
	m.runs[day] = run
	delete(m.reports, day)
	return api.ReconciliationClaim{RunID: runID, Day: day, Provider: provider, AttemptCount: attempt}, nil
}

// FinishReconciliation closes a held claim as done. It verifies the claim
// still owns the running row; a mismatched claim returns ErrReconciliationFenced.
// The governance callback rides the same in-memory unit: a callback failure
// rolls back only the finish's done header, items and report; the committed
// claim row stays running and the previous attempt is not restored.
func (m *Memory) FinishReconciliation(_ context.Context, claim api.ReconciliationClaim, report api.ReconcileReport, then func(tx.Tx) error) error {
	m.mu.Lock()
	existing, ok := m.runs[claim.Day]
	if !ok || existing.ID != claim.RunID || existing.AttemptCount != claim.AttemptCount || existing.Status != api.ReconciliationStatusRunning {
		m.mu.Unlock()
		return api.ErrReconciliationFenced
	}
	m.storeReconciliation(report, api.ReconciliationStatusDone)
	m.mu.Unlock()

	if then == nil {
		return nil
	}
	if err := then(memoryTx{}); err != nil {
		m.mu.Lock()
		delete(m.runItems, report.RunID)
		delete(m.reports, claim.Day)
		m.runs[claim.Day] = existing
		m.mu.Unlock()
		return err
	}
	return nil
}

// FailReconciliation records a held claim as failed, after the same claim
// verification; a mismatched claim returns ErrReconciliationFenced.
func (m *Memory) FailReconciliation(_ context.Context, claim api.ReconciliationClaim, failureCode, failureSummary string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.runs[claim.Day]
	if !ok || existing.ID != claim.RunID || existing.AttemptCount != claim.AttemptCount || existing.Status != api.ReconciliationStatusRunning {
		return api.ErrReconciliationFenced
	}
	existing.Status = api.ReconciliationStatusFailed
	existing.FinishedAt = m.now
	existing.LeaseExpiresAt = time.Time{}
	existing.FailureCode = failureCode
	existing.FailureSummary = failureSummary
	m.runs[claim.Day] = existing
	return nil
}

// storeReconciliation applies one finished run to the in-memory maps. The caller
// holds the lock. The terminal write keeps the attempt count and the attempt's
// start time, clears the lease and failure record, and stamps finished_at, the
// same lifecycle the store's conditional UPDATE applies on a successful finish.
func (m *Memory) storeReconciliation(report api.ReconcileReport, status string) {
	m.reports[report.Day] = report
	previous, hadPrevious := m.runs[report.Day]
	if hadPrevious {
		delete(m.runItems, previous.ID)
	}
	run := api.ReconciliationRun{
		ID:           report.RunID,
		Day:          report.Day,
		Provider:     report.Provider,
		Status:       status,
		Checked:      report.Checked,
		Mismatched:   report.Mismatched,
		CreatedAt:    m.now,
		AttemptCount: previous.AttemptCount,
		StartedAt:    previous.StartedAt,
		FinishedAt:   m.now,
	}
	m.runs[report.Day] = run
	items := make([]api.ReconciliationItem, 0, len(report.Items))
	for i, raw := range report.Items {
		parts := strings.SplitN(raw, "|", 3)
		for len(parts) < 3 {
			parts = append(parts, "")
		}
		items = append(items, api.ReconciliationItem{
			ID: fmt.Sprintf("%s-%d", report.RunID, i), RunID: report.RunID,
			PaymentOrderID: parts[1], Kind: parts[0], Detail: parts[2], CreatedAt: m.now,
		})
	}
	m.runItems[report.RunID] = items
}

// leaseExpiredMemory mirrors the store's lease lapse rule: an empty lease is
// already expired.
func leaseExpiredMemory(leaseExpiresAt, now time.Time) bool {
	return leaseExpiresAt.IsZero() || !now.Before(leaseExpiresAt)
}

// ---- api.Gateway ----

func (g *fakeGateway) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	g.openCalls++
	return "prov-" + order.ID, "https://pay.example/" + order.ID, g.openErr
}

func (g *fakeGateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	g.parseCalls++
	if g.parseErr != nil {
		return api.Notification{}, g.parseErr
	}
	if g.scripted != nil {
		return *g.scripted, nil
	}
	return notification, nil
}

func (g *fakeGateway) Settlements(_ context.Context, _ string) ([]api.PaymentOrder, error) {
	return g.settlements, nil
}

func (g *fakeGateway) Query(_ context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	g.queryCalls++
	if g.queryErr != nil {
		return api.PaymentOrder{}, g.queryErr
	}
	if g.queryOrder == nil {
		// The provider does not know this order: the documented "not paid".
		return api.PaymentOrder{}, nil
	}
	settled := *g.queryOrder
	if settled.ProviderOrderID == "" {
		settled.ProviderOrderID = order.ProviderOrderID
	}
	if settled.Provider == "" {
		settled.Provider = order.Provider
	}
	return settled, nil
}

func (g *fakeGateway) Close(_ context.Context, _ api.PaymentOrder) error {
	g.closeCalls++
	return g.closeErr
}

// ---- api.Creditor ----

func (m *Memory) CreditTopup(_ context.Context, credit billingapi.TopupEntry) (billingapi.TopupResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.credits[credit.ReferenceKey]; ok {
		return billingapi.TopupResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyCredited: true}, nil
	}
	m.credits[credit.ReferenceKey] = credit
	return billingapi.TopupResult{AvailableMicrocredits: credit.AmountMicrocredits, AlreadyCredited: false}, nil
}

// ---- api.CommissionSink ----

func (m *Memory) RecordCommission(_ context.Context, request affiliateapi.CommissionForOrderRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, commit := range m.commits {
		if commit.OrderID == request.OrderID {
			return nil
		}
	}
	m.commits = append(m.commits, request)
	return nil
}

// ---- api.StorageGrant ----

func (m *Memory) IssueStorageGrant(_ context.Context, grant storagequotaapi.IssueGrantRequest) (api.StorageGrantResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.grants[grant.ReferenceKey]; ok {
		return api.StorageGrantResult{AlreadyIssued: true}, nil
	}
	m.grants[grant.ReferenceKey] = grant
	return api.StorageGrantResult{}, nil
}

// RevokeStorageGrant records one entitlement reclaim under the reference key.
// A repeat call against the same key is idempotent: it overwrites the recorded
// reclaim and writes nothing a second time.
func (m *Memory) RevokeStorageGrant(_ context.Context, request api.StorageGrantReclaimRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if request.ReferenceKey == "" {
		return api.ErrInvalidRequest
	}
	m.reclaims[request.ReferenceKey] = request
	return nil
}

// ReclaimCount records how many entitlements the reclaim seam accepted.
func (m *Memory) ReclaimCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.reclaims)
}

// ReclaimByReference returns the stored reclaim under the reference key, if any.
func (m *Memory) ReclaimByReference(referenceKey string) (api.StorageGrantReclaimRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reclaim, ok := m.reclaims[referenceKey]
	return reclaim, ok
}

// ReverseCredits records one top-up reversal under the reference key. A repeat
// call against the same key is idempotent: it reports AlreadyReversed and
// writes nothing a second time, mirroring the billing ledger seam.
func (m *Memory) ReverseCredits(_ context.Context, entry billingapi.ReversalEntry) (billingapi.ReversalResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.reversals[entry.ReferenceKey]; ok {
		return billingapi.ReversalResult{AvailableMicrocredits: existing.AmountMicrocredits, AlreadyReversed: true}, nil
	}
	m.reversals[entry.ReferenceKey] = entry
	return billingapi.ReversalResult{AvailableMicrocredits: entry.AmountMicrocredits, AlreadyReversed: false}, nil
}

// ReversalCount records how many reversals the reversal seam accepted.
func (m *Memory) ReversalCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.reversals)
}

// ReversalByReference returns the stored reversal under the reference key, if any.
func (m *Memory) ReversalByReference(referenceKey string) (billingapi.ReversalEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reversal, ok := m.reversals[referenceKey]
	return reversal, ok
}

// ---- api.ChannelConfigs ----

func (m *Memory) List(ctx context.Context) ([]api.ChannelConfigRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.ChannelConfigRecord, 0, len(m.configs))
	for _, record := range m.configs {
		out = append(out, record)
	}
	return out, nil
}

func (m *Memory) Get(ctx context.Context, channelID string) (api.ChannelConfigRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.configs[channelID], nil
}

func (m *Memory) Save(ctx context.Context, record api.ChannelConfigRecord) (api.ChannelConfigRecord, error) {
	return m.SaveThen(ctx, record, nil)
}

func (m *Memory) SaveThen(_ context.Context, record api.ChannelConfigRecord, then func(tx.Tx) error) (api.ChannelConfigRecord, error) {
	m.mu.Lock()
	previous, had := m.configs[record.ChannelID]
	m.configs[record.ChannelID] = record
	m.mu.Unlock()
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			if had {
				m.configs[record.ChannelID] = previous
			} else {
				delete(m.configs, record.ChannelID)
			}
			m.mu.Unlock()
			return api.ChannelConfigRecord{}, err
		}
	}
	return record, nil
}

func (m *Memory) GetSettings(ctx context.Context) (api.PaymentSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings, nil
}

func (m *Memory) SaveSettings(ctx context.Context, settings api.PaymentSettings) (api.PaymentSettings, error) {
	return m.SaveSettingsThen(ctx, settings, nil)
}

func (m *Memory) SaveSettingsThen(_ context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error) {
	m.mu.Lock()
	previous := m.settings
	m.settings = settings
	m.mu.Unlock()
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			m.settings = previous
			m.mu.Unlock()
			return api.PaymentSettings{}, err
		}
	}
	return settings, nil
}

// ---- api.ShopProductWrite ----

func (m *Memory) CreateProduct(_ context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error) {
	m.mu.Lock()
	m.products[product.ID] = product
	m.mu.Unlock()
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			delete(m.products, product.ID)
			m.mu.Unlock()
			return api.Product{}, err
		}
	}
	return product, nil
}

func (m *Memory) UpdateProduct(_ context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error) {
	m.mu.Lock()
	previous, ok := m.products[product.ID]
	if !ok {
		m.mu.Unlock()
		return api.Product{}, api.ErrNotFound
	}
	m.products[product.ID] = product
	m.mu.Unlock()
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			m.products[product.ID] = previous
			m.mu.Unlock()
			return api.Product{}, err
		}
	}
	return product, nil
}

func (m *Memory) ActivateProduct(_ context.Context, id string, active bool, then func(tx.Tx) error) (api.Product, error) {
	m.mu.Lock()
	previous, ok := m.products[id]
	if !ok {
		m.mu.Unlock()
		return api.Product{}, api.ErrNotFound
	}
	updated := previous
	updated.Active = active
	m.products[id] = updated
	m.mu.Unlock()
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.mu.Lock()
			m.products[id] = previous
			m.mu.Unlock()
			return api.Product{}, err
		}
	}
	return updated, nil
}

// ChannelConfigCount reports how many channel configs are stored (the newest
// version per channel), so a test can prove a refused write persisted nothing.
func (m *Memory) ChannelConfigCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.configs)
}

// ConfigRecord returns the stored newest version of one channel.
func (m *Memory) ConfigRecord(channelID string) (api.ChannelConfigRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	record, ok := m.configs[channelID]
	return record, ok
}

// StoredSettings returns the singleton settings row directly.
func (m *Memory) StoredSettings() api.PaymentSettings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings
}

// ConfigRecordDigest returns the config digest of one channel's newest version.
func (m *Memory) ConfigRecordDigest(channelID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.configs[channelID].ConfigDigest
}

// bundle is one wired implementation over one fake.
type bundle struct {
	fake         *Memory
	pay          api.Pay
	main         api.Maintenance
	admin        api.PaymentAdminRead
	write        api.AdminWrite
	export       api.AdminExport
	channelRead  api.AdminChannelRead
	channelWrite api.AdminChannelWrite
	productWrite api.AdminProductWrite
}

// Run exercises every contract with one positive and one decisive negative case.
func Run[T any](t *testing.T, newPayment func(api.Deps) (T, error)) {
	t.Helper()

	setup := func(t *testing.T) *bundle {
		t.Helper()
		fake := newMemory()
		built, err := newPayment(fake.deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asAny := any(built)
		pay, ok := asAny.(api.Pay)
		if !ok {
			t.Fatalf("%T does not implement api.Pay", built)
		}
		main, ok := asAny.(api.Maintenance)
		if !ok {
			t.Fatalf("%T does not implement api.Maintenance", built)
		}
		admin, ok := asAny.(api.PaymentAdminRead)
		if !ok {
			t.Fatalf("%T does not implement api.PaymentAdminRead", built)
		}
		write, ok := asAny.(api.AdminWrite)
		if !ok {
			t.Fatalf("%T does not implement api.AdminWrite", built)
		}
		export, ok := asAny.(api.AdminExport)
		if !ok {
			t.Fatalf("%T does not implement api.AdminExport", built)
		}
		channelRead, ok := asAny.(api.AdminChannelRead)
		if !ok {
			t.Fatalf("%T does not implement api.AdminChannelRead", built)
		}
		channelWrite, ok := asAny.(api.AdminChannelWrite)
		if !ok {
			t.Fatalf("%T does not implement api.AdminChannelWrite", built)
		}
		productWrite, ok := asAny.(api.AdminProductWrite)
		if !ok {
			t.Fatalf("%T does not implement api.AdminProductWrite", built)
		}
		return &bundle{fake: fake, pay: pay, main: main, admin: admin, write: write, export: export,
			channelRead: channelRead, channelWrite: channelWrite, productWrite: productWrite}
	}
	ctx := context.Background()

	t.Run("create_order_starts_checkout_and_replays_idempotently", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)

		order, err := b.pay.CreateOrder(ctx, "u1", "credits-100", "key-1")
		if err != nil {
			t.Fatalf("create order: %v", err)
		}
		if order.Status != "pending" || order.ProviderOrderID == "" || order.PayURL == "" {
			t.Fatalf("order = %+v", order)
		}
		if active, err := b.fake.ActivePayments(ctx, "u1"); err != nil || active != 1 {
			t.Fatalf("active = %d, err %v", active, err)
		}

		// A replay of the same idempotency key returns the stored order without a
		// second gateway checkout.
		replayed, err := b.pay.CreateOrder(ctx, "u1", "credits-100", "key-1")
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if replayed.ID != order.ID || b.fake.gateway.openCalls != 1 {
			t.Fatalf("replayed = %+v, openCalls=%d", replayed, b.fake.gateway.openCalls)
		}

		// An unknown product is not on sale.
		if _, err := b.pay.CreateOrder(ctx, "u1", "missing", "key-2"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing product err = %v, want ErrNotFound", err)
		}
	})

	t.Run("paid_callback_credits_once_and_replays_without_double_credit", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		notify := api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		paid, err := b.pay.HandleNotify(ctx, notify)
		if err != nil {
			t.Fatalf("handle notify: %v", err)
		}
		if paid.Status != "paid" || paid.TradeNo != "t-1" {
			t.Fatalf("paid = %+v", paid)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1", b.fake.CreditCount())
		}
		if b.fake.CommissionCount() != 1 {
			t.Fatalf("commission requests = %d, want 1", b.fake.CommissionCount())
		}

		// A redelivered callback on an already-paid order credits nothing a second
		// time: the facade returns the paid order without another ledger call.
		replayed, err := b.pay.HandleNotify(ctx, notify)
		if err != nil {
			t.Fatalf("replay notify: %v", err)
		}
		if replayed.Status != "paid" {
			t.Fatalf("replayed = %+v", replayed)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1 (paid replay does not re-credit)", b.fake.CreditCount())
		}
		if b.fake.CommissionCount() != 1 {
			t.Fatalf("commission requests = %d, want 1", b.fake.CommissionCount())
		}
	})

	t.Run("evidence_mismatch_is_refused", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		cases := map[string]api.Notification{
			"amount":   {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 200, Currency: "CNY", Status: "paid"},
			"currency": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, TradeNo: "t-1", PaidCents: 100, Currency: "USD", Status: "paid"},
			"trade_no": {Provider: "testpay", ProviderOrderID: order.ProviderOrderID, PaidCents: 100, Currency: "CNY", Status: "paid"},
		}
		for name, notify := range cases {
			if _, err := b.pay.HandleNotify(ctx, notify); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
			}
		}
		if b.fake.CreditCount() != 0 {
			t.Fatalf("creditor entries = %d, want 0 (refused evidence never credits)", b.fake.CreditCount())
		}
		current, err := b.fake.Find(ctx, "testpay", order.ProviderOrderID)
		if err != nil || current.Status != "pending" {
			t.Fatalf("current = %+v, err %v, want pending", current, err)
		}
	})

	t.Run("closed_callback_closes_order", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		closed, err := b.pay.HandleNotify(ctx, api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID, Status: "closed",
		})
		if err != nil {
			t.Fatalf("close notify: %v", err)
		}
		if closed.Status != "closed" {
			t.Fatalf("closed = %+v", closed)
		}
		if b.fake.CreditCount() != 0 {
			t.Fatalf("creditor entries = %d, want 0", b.fake.CreditCount())
		}
	})

	t.Run("reconcile_records_matched_and_missing_order", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		// A paid callback commits the local order.
		notify := api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		b.fake.gateway.scripted = &notify
		if _, err := b.pay.HandleNotify(ctx, notify); err != nil {
			t.Fatalf("paid notify: %v", err)
		}

		// Provider settlements: the paid order matches, plus one unknown order.
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: "paid"},
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}
		report, err := b.pay.Reconcile(ctx, "2026-12-17")
		if err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if report.Checked != 2 || report.Mismatched != 1 {
			t.Fatalf("report = %+v, want checked 2 mismatched 1", report)
		}
		joined := strings.Join(report.Items, "\n")
		if !strings.Contains(joined, "matched|order-1|") || !strings.Contains(joined, "missing_order|") {
			t.Fatalf("items = %q", joined)
		}
	})

	t.Run("notification_inbox_retries_and_credits_once", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		// The first delivery fails with a retryable store outage; the facade records
		// the callback in the durable inbox instead of dropping it.
		b.fake.gateway.parseErr = api.ErrStoreUnavailable
		notify := api.Notification{
			Provider: "testpay", EventID: "evt-1", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		if _, err := b.pay.HandleNotify(ctx, notify); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("first notify err = %v, want ErrStoreUnavailable", err)
		}
		attempts, err := b.fake.NotificationAttempts(ctx, "testpay", "evt-1")
		if err != nil || attempts != 1 {
			t.Fatalf("inbox attempts = %d, err %v", attempts, err)
		}

		// Not due yet: the retry sweep processes nothing.
		if processed, err := b.main.RetryPaymentNotifications(ctx, b.fake.now, 32); err != nil || processed != 0 {
			t.Fatalf("retry before due = %d, %v; want 0, nil", processed, err)
		}

		// Advance clock to the retry instant, recover the gateway: the retry pays
		// the order, credits exactly one top-up entry and marks the row processed.
		b.fake.now = b.fake.now.Add(15 * time.Second)
		b.fake.gateway.parseErr = nil
		b.fake.gateway.scripted = &notify
		processed, err := b.main.RetryPaymentNotifications(ctx, b.fake.now, 32)
		if err != nil {
			t.Fatalf("retry sweep: %v", err)
		}
		if processed != 1 {
			t.Fatalf("processed = %d, want 1", processed)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1", b.fake.CreditCount())
		}
		current, err := b.fake.Find(ctx, "testpay", order.ProviderOrderID)
		if err != nil || current.Status != "paid" {
			t.Fatalf("current = %+v, err %v, want paid", current, err)
		}

		// The inbox row is processed: a second sweep replays nothing.
		processed, err = b.main.RetryPaymentNotifications(ctx, b.fake.now.Add(2*time.Minute), 32)
		if err != nil {
			t.Fatalf("second sweep: %v", err)
		}
		if processed != 0 {
			t.Fatalf("second sweep processed = %d, want 0", processed)
		}
	})

	t.Run("admin_read_lists_orders_and_reconciliation_rows", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		b.fake.seedOrder("order-a", "u1", "credits-100", "pending", b.fake.now.Add(-2*time.Hour))
		b.fake.seedOrder("order-b", "u2", "credits-100", "closed", b.fake.now.Add(-time.Hour))

		page, err := b.admin.ListOrders(ctx, api.PaymentOrderQuery{Keyword: "u", Page: 1, PageSize: 1})
		if err != nil {
			t.Fatalf("list orders: %v", err)
		}
		if page.Total != 2 || len(page.Orders) != 1 || page.Page != 1 || page.PageSize != 1 {
			t.Fatalf("page = %+v, want total 2 with one row", page)
		}
		filtered, err := b.admin.ListOrders(ctx, api.PaymentOrderQuery{Status: "closed"})
		if err != nil || filtered.Total != 1 || filtered.Orders[0].ID != "order-b" {
			t.Fatalf("status filter = %+v err=%v", filtered, err)
		}
		if _, err := b.admin.ListOrders(ctx, api.PaymentOrderQuery{TimeField: "updated"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("unknown time_field err = %v, want ErrInvalidRequest", err)
		}

		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)
		notify := api.Notification{
			Provider: "testpay", ProviderOrderID: order.ProviderOrderID,
			TradeNo: "t-1", PaidCents: 100, Currency: "CNY", Status: "paid",
		}
		b.fake.gateway.scripted = &notify
		if _, err := b.pay.HandleNotify(ctx, notify); err != nil {
			t.Fatalf("paid notify: %v", err)
		}
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: "paid"},
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}
		report, err := b.pay.Reconcile(ctx, "2026-12-17")
		if err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		runs, err := b.admin.ListReconciliations(ctx, api.ReconciliationQuery{})
		if err != nil || runs.Total != 1 || runs.Runs[0].ID != report.RunID || runs.Runs[0].Day != "2026-12-17" {
			t.Fatalf("runs = %+v err=%v", runs, err)
		}
		items, err := b.admin.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: report.RunID})
		if err != nil || items.Total != 2 {
			t.Fatalf("items = %+v err=%v", items, err)
		}
		mismatched, err := b.admin.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: report.RunID, Result: "missing_order"})
		if err != nil || mismatched.Total != 1 || mismatched.Items[0].Kind != "missing_order" {
			t.Fatalf("filtered items = %+v err=%v", mismatched, err)
		}
	})

	t.Run("admin_write_requires_an_actor_and_touches_nothing_without_one", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)

		if _, err := b.write.RunReconciliation(ctx, "   ", "2026-12-17", ""); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("reconcile err = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.write.QueryOrder(ctx, "", order.ID); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query err = %v, want ErrInvalidRequest", err)
		}
		if _, err := b.write.CloseOrder(ctx, "", order.ID); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("close err = %v, want ErrInvalidRequest", err)
		}
		if b.fake.audit.count() != 0 {
			t.Fatalf("audit entries = %d, want 0 (a refused write is never audited)", b.fake.audit.count())
		}
		if b.fake.gateway.queryCalls != 0 {
			t.Fatalf("provider query calls = %d, want 0", b.fake.gateway.queryCalls)
		}
		current, err := b.fake.FindByID(ctx, order.ID)
		if err != nil || current.Status != "pending" {
			t.Fatalf("order = %+v, err %v, want pending", current, err)
		}
		if len(b.fake.reports) != 0 || len(b.fake.runs) != 0 {
			t.Fatalf("reports = %d runs = %d, want none", len(b.fake.reports), len(b.fake.runs))
		}
	})

	t.Run("admin_query_and_close_reuse_the_credit_and_close_rules", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		first := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)
		b.fake.gateway.queryOrder = &api.PaymentOrder{Status: "paid", TradeNo: "t-1", PaidCents: 100, Currency: "CNY"}

		paid, err := b.write.QueryOrder(ctx, "admin-1", first.ID)
		if err != nil {
			t.Fatalf("query order: %v", err)
		}
		if paid.Status != "paid" || paid.TradeNo != "t-1" {
			t.Fatalf("paid = %+v", paid)
		}
		if b.fake.CreditCount() != 1 {
			t.Fatalf("creditor entries = %d, want 1", b.fake.CreditCount())
		}
		entry := b.fake.audit.last()
		if b.fake.audit.count() != 1 || entry.Action != "payment.admin_order_query" ||
			entry.TargetType != "payment_order" || entry.TargetID != first.ID ||
			entry.ActorUserID != "admin-1" ||
			entry.Metadata["from_status"] != "pending" || entry.Metadata["to_status"] != "paid" ||
			entry.Metadata["trade_no"] != "t-1" {
			t.Fatalf("audit = %+v (count %d)", entry, b.fake.audit.count())
		}

		// A terminal order is returned unchanged: no provider call, no second
		// audit, no second credit.
		calls := b.fake.gateway.queryCalls
		again, err := b.write.QueryOrder(ctx, "admin-1", first.ID)
		if err != nil || again.Status != "paid" {
			t.Fatalf("terminal query = %+v, err %v", again, err)
		}
		if b.fake.gateway.queryCalls != calls || b.fake.audit.count() != 1 || b.fake.CreditCount() != 1 {
			t.Fatalf("terminal query was not a no-op: calls %d (was %d), audit %d, credits %d",
				b.fake.gateway.queryCalls, calls, b.fake.audit.count(), b.fake.CreditCount())
		}

		// Closing an order that the provider reports as paid credits it instead
		// of closing it: the close never drops a collected payment.
		second := b.fake.seedOrder("order-2", "u1", "credits-100", "pending", b.fake.now)
		credited, err := b.write.CloseOrder(ctx, "admin-1", second.ID)
		if err != nil {
			t.Fatalf("close paid order: %v", err)
		}
		if credited.Status != "paid" {
			t.Fatalf("close of a paid order = %+v, want paid", credited)
		}
		entry = b.fake.audit.last()
		if entry.Action != "payment.admin_order_close" || entry.TargetID != second.ID || entry.Metadata["to_status"] != "paid" {
			t.Fatalf("close audit = %+v", entry)
		}

		// The provider explicitly does not know the order: it is closed locally
		// and its stock unit comes back.
		b.fake.gateway.queryOrder = nil
		third := b.fake.seedOrder("order-3", "u1", "credits-100", "pending", b.fake.now)
		stockBefore := b.fake.products["credits-100"].Stock
		closed, err := b.write.CloseOrder(ctx, "admin-1", third.ID)
		if err != nil {
			t.Fatalf("close unpaid order: %v", err)
		}
		if closed.Status != "closed" || closed.StockReserved {
			t.Fatalf("closed = %+v", closed)
		}
		if stock := b.fake.products["credits-100"].Stock; stock != stockBefore+1 {
			t.Fatalf("stock = %d, want %d (the reserved unit returns)", stock, stockBefore+1)
		}
		entry = b.fake.audit.last()
		if entry.Action != "payment.admin_order_close" || entry.Metadata["to_status"] != "closed" {
			t.Fatalf("local close audit = %+v", entry)
		}

		// An unknown order is not found, and a repeated close of the now closed
		// order changes nothing further.
		if _, err := b.write.QueryOrder(ctx, "admin-1", "missing-order"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("unknown order err = %v, want ErrNotFound", err)
		}
		audits := b.fake.audit.count()
		if _, err := b.write.CloseOrder(ctx, "admin-1", third.ID); err != nil {
			t.Fatalf("repeat close: %v", err)
		}
		if b.fake.audit.count() != audits {
			t.Fatalf("repeat close wrote %d audit entries, want 0", b.fake.audit.count()-audits)
		}
	})

	t.Run("admin_write_fails_closed_when_the_provider_is_unavailable", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)
		stockBefore := b.fake.products["credits-100"].Stock
		b.fake.gateway.queryErr = errors.New("provider transport failure")

		if _, err := b.write.QueryOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrGatewayUnavailable) {
			t.Fatalf("query err = %v, want ErrGatewayUnavailable", err)
		}
		// A close refuses to run when the channel state is unknown: the order
		// keeps its stock unit and stays pending.
		if _, err := b.write.CloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrGatewayUnavailable) {
			t.Fatalf("close err = %v, want ErrGatewayUnavailable", err)
		}
		current, err := b.fake.FindByID(ctx, order.ID)
		if err != nil || current.Status != "pending" || !current.StockReserved {
			t.Fatalf("order = %+v, err %v, want pending with stock reserved", current, err)
		}
		if stock := b.fake.products["credits-100"].Stock; stock != stockBefore {
			t.Fatalf("stock = %d, want %d (an unavailable provider releases nothing)", stock, stockBefore)
		}
		if b.fake.audit.count() != 0 || b.fake.CreditCount() != 0 {
			t.Fatalf("audit = %d credits = %d, want none", b.fake.audit.count(), b.fake.CreditCount())
		}
	})

	t.Run("admin_reconciliation_is_audited_in_the_run_transaction", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}

		report, err := b.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay")
		if err != nil {
			t.Fatalf("admin reconcile: %v", err)
		}
		if report.Checked != 1 || report.Mismatched != 1 {
			t.Fatalf("report = %+v, want one mismatched row", report)
		}
		entry := b.fake.audit.last()
		if b.fake.audit.count() != 1 || entry.Action != "payment.admin_reconciliation_run" ||
			entry.TargetType != "payment_reconciliation_run" || entry.TargetID != report.RunID ||
			entry.Metadata["day"] != "2026-12-17" || entry.Metadata["checked"] != "1" {
			t.Fatalf("audit = %+v (count %d)", entry, b.fake.audit.count())
		}
		runs, err := b.admin.ListReconciliations(ctx, api.ReconciliationQuery{})
		if err != nil || runs.Total != 1 || runs.Runs[0].ID != report.RunID {
			t.Fatalf("runs = %+v, err %v", runs, err)
		}

		// The second run's claim B overwrites finished batch A, then its audit
		// append fails: the finish transaction rolls back only its done header,
		// counts and items. The committed claim B stays running as attempt 2; A
		// is gone, neither A's nor B's items survive, and no new audit entry is
		// written.
		b.fake.audit.err = errors.New("audit journal down")
		if _, err := b.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay"); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("reconcile with a failing audit err = %v, want ErrStoreUnavailable", err)
		}
		kept, err := b.admin.ListReconciliations(ctx, api.ReconciliationQuery{})
		if err != nil || kept.Total != 1 {
			t.Fatalf("runs after failed finish = %+v, err %v, want one running claim", kept, err)
		}
		residual := kept.Runs[0]
		if residual.ID == report.RunID || residual.Status != api.ReconciliationStatusRunning {
			t.Fatalf("residual run = %+v, want a new running attempt, not the finished batch", residual)
		}
		if residual.AttemptCount != 2 || residual.Checked != 0 || residual.Mismatched != 0 ||
			!residual.FinishedAt.IsZero() || residual.FailureCode != "" {
			t.Fatalf("residual run = %+v, want running attempt 2 with cleared counts and failure record", residual)
		}
		for _, runID := range []string{report.RunID, residual.ID} {
			items, err := b.admin.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: runID})
			if err != nil || items.Total != 0 {
				t.Fatalf("items for %s = %+v, err %v, want 0", runID, items, err)
			}
		}
		if b.fake.audit.count() != 1 {
			t.Fatalf("audit entries = %d, want only the first successful run's entry", b.fake.audit.count())
		}
		b.fake.audit.err = nil

		// The same rollback protects an order write: a failed audit append
		// leaves the order pending with its stock unit still reserved.
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "pending", b.fake.now)
		stockBefore := b.fake.products["credits-100"].Stock
		b.fake.audit.err = errors.New("audit journal down")
		if _, err := b.write.CloseOrder(ctx, "admin-1", order.ID); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("close with a failing audit err = %v, want ErrStoreUnavailable", err)
		}
		current, err := b.fake.FindByID(ctx, order.ID)
		if err != nil || current.Status != "pending" || !current.StockReserved {
			t.Fatalf("order = %+v, err %v, want pending with stock reserved", current, err)
		}
		if stock := b.fake.products["credits-100"].Stock; stock != stockBefore {
			t.Fatalf("stock = %d, want %d", stock, stockBefore)
		}
	})

	t.Run("admin_reconciliation_rerun_replaces_the_day_run_once", func(t *testing.T) {
		b := setup(t)
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}
		first, err := b.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay")
		if err != nil {
			t.Fatalf("first reconcile: %v", err)
		}
		second, err := b.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay")
		if err != nil {
			t.Fatalf("second reconcile: %v", err)
		}
		if first.RunID == second.RunID {
			t.Fatalf("re-run reused run id %q", first.RunID)
		}
		// Same-day re-runs overwrite the day's batch: still one stored run, now the
		// second one, with one audit entry per successful run.
		runs, err := b.admin.ListReconciliations(ctx, api.ReconciliationQuery{})
		if err != nil || runs.Total != 1 || runs.Runs[0].ID != second.RunID {
			t.Fatalf("runs after re-run = %+v, err %v; want one run %q", runs, err, second.RunID)
		}
		items, err := b.admin.ListReconciliationItems(ctx, api.ReconciliationItemQuery{RunID: second.RunID})
		if err != nil || items.Total != 1 {
			t.Fatalf("items after re-run = %+v, err %v; want one item under the new run", items, err)
		}
		if b.fake.audit.count() != 2 {
			t.Fatalf("audit entries = %d, want one per successful run", b.fake.audit.count())
		}
	})

	t.Run("admin_exports_render_bom_crlf_sanitized_and_empty_csv", func(t *testing.T) {
		b := setup(t)
		b.fake.seedOrder("=cmd", "+1", "@mail", "paid", b.fake.now)
		b.fake.seedOrder("-order", "u2", "credits-100", "pending", b.fake.now.Add(-time.Hour))

		// Page and page_size are ignored by the export: an out-of-range pair
		// neither fails nor limits the rows.
		out, err := b.export.ExportOrdersCSV(ctx, api.PaymentOrderQuery{Page: -7, PageSize: 99999})
		if err != nil {
			t.Fatalf("export orders: %v", err)
		}
		text := string(out)
		const orderHeader = "\ufeffid,user_id,product_id,product_name,provider,provider_order_id,trade_no,amount_cents,paid_cents,currency,status,credited_microcredits,created_at,paid_at,credited_at,refunded_at,refunded_by,refund_reason\r\n"
		if !strings.HasPrefix(text, orderHeader) {
			t.Fatalf("orders csv header = %q", text)
		}
		for _, want := range []string{"'=cmd", "'+1", "'@mail", "'-order"} {
			if !strings.Contains(text, want) {
				t.Fatalf("sanitized field %q missing in orders csv: %q", want, text)
			}
		}
		if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
			t.Fatalf("orders csv carries a bare LF instead of CRLF: %q", text)
		}
		paid, err := b.export.ExportOrdersCSV(ctx, api.PaymentOrderQuery{Status: "paid"})
		if err != nil {
			t.Fatalf("export paid orders: %v", err)
		}
		if rows := strings.Count(string(paid), "\r\n"); rows != 2 {
			t.Fatalf("paid export lines = %d, want header + one row (csv=%q)", rows, paid)
		}

		// Empty result sets still return the header document, never an error.
		empty := setup(t)
		emptyOrders, err := empty.export.ExportOrdersCSV(ctx, api.PaymentOrderQuery{})
		if err != nil || string(emptyOrders) != orderHeader {
			t.Fatalf("empty orders csv = %q, err %v", emptyOrders, err)
		}
		emptyRuns, err := empty.export.ExportReconciliationsCSV(ctx, api.ReconciliationQuery{})
		if err != nil || string(emptyRuns) != "\ufeffid,day,provider,status,checked,mismatched,created_at\r\n" {
			t.Fatalf("empty runs csv = %q, err %v", emptyRuns, err)
		}
		report, err := empty.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay")
		if err != nil {
			t.Fatalf("empty run reconcile: %v", err)
		}
		emptyItems, err := empty.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: report.RunID})
		if err != nil || string(emptyItems) != "\ufeffid,run_id,payment_order_id,kind,detail,created_at\r\n" {
			t.Fatalf("empty items csv = %q, err %v", emptyItems, err)
		}
	})

	t.Run("admin_item_export_checks_run_state_and_honors_the_kind_filter", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		order := b.fake.seedOrder("order-1", "u1", "credits-100", "paid", b.fake.now)
		b.fake.gateway.settlements = []api.PaymentOrder{
			{Provider: "testpay", ProviderOrderID: order.ProviderOrderID, AmountCents: 100, Currency: "CNY", TradeNo: "", Status: "paid"},
			{Provider: "testpay", ProviderOrderID: "prov-unknown", AmountCents: 100, Currency: "CNY", Status: "paid"},
		}
		report, err := b.write.RunReconciliation(ctx, "admin-1", "2026-12-17", "testpay")
		if err != nil {
			t.Fatalf("admin reconcile: %v", err)
		}

		// Runs export honors the status and day filters.
		runs, err := b.export.ExportReconciliationsCSV(ctx, api.ReconciliationQuery{Status: "done", From: "2026-12-17", To: "2026-12-17"})
		if err != nil {
			t.Fatalf("export runs: %v", err)
		}
		if !strings.Contains(string(runs), report.RunID) || !strings.Contains(string(runs), ",done,2,1,") {
			t.Fatalf("runs csv = %q, want the stored run row", runs)
		}
		if _, err := b.export.ExportReconciliationsCSV(ctx, api.ReconciliationQuery{From: "2026/12/17"}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("bad run date err = %v, want ErrInvalidRequest", err)
		}

		// The item export honors the exact kind filter and includes the header.
		all, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: report.RunID})
		if err != nil {
			t.Fatalf("export all items: %v", err)
		}
		if !strings.HasPrefix(string(all), "\ufeffid,run_id,payment_order_id,kind,detail,created_at\r\n") {
			t.Fatalf("items csv header = %q", all)
		}
		if !strings.Contains(string(all), ",matched,") || !strings.Contains(string(all), ",missing_order,") {
			t.Fatalf("all items csv = %q, want matched and missing_order", all)
		}
		filtered, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: report.RunID, Result: "missing_order"})
		if err != nil {
			t.Fatalf("export filtered items: %v", err)
		}
		if !strings.Contains(string(filtered), ",missing_order,") || strings.Contains(string(filtered), ",matched,") {
			t.Fatalf("filtered items csv = %q, want only missing_order rows", filtered)
		}

		// Defensive run gates: an unknown run is not found, a run not in the done
		// state is a conflict, and neither renders an item row.
		if _, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: "missing-run"}); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing run export err = %v, want ErrNotFound", err)
		}
		if !b.fake.setRunStatus(report.RunID, "running") {
			t.Fatal("could not mark the run running")
		}
		if _, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: report.RunID}); !errors.Is(err, api.ErrIllegalTransition) {
			t.Fatalf("non-done run export err = %v, want ErrIllegalTransition", err)
		}
		b.fake.setRunStatus(report.RunID, "done")
		if _, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: report.RunID}); err != nil {
			t.Fatalf("done run export after restore: %v", err)
		}
	})

	t.Run("admin_exports_refuse_more_than_the_shared_row_cap", func(t *testing.T) {
		b := setup(t)
		b.fake.seedExportOrders("cap-order", api.MaxExportRows+1, b.fake.now)
		if out, err := b.export.ExportOrdersCSV(ctx, api.PaymentOrderQuery{}); !errors.Is(err, api.ErrLimitExceeded) || out != nil {
			t.Fatalf("over-cap orders export = %q, err %v, want nil + ErrLimitExceeded", out, err)
		}
		b.fake.seedExportRuns("cap-run", api.MaxExportRows+1)
		if out, err := b.export.ExportReconciliationsCSV(ctx, api.ReconciliationQuery{}); !errors.Is(err, api.ErrLimitExceeded) || out != nil {
			t.Fatalf("over-cap runs export = %q, err %v, want nil + ErrLimitExceeded", out, err)
		}
		b.fake.seedExportItems("cap-item-run", api.MaxExportRows+1)
		if out, err := b.export.ExportReconciliationItemsCSV(ctx, api.ReconciliationItemQuery{RunID: "cap-item-run"}); !errors.Is(err, api.ErrLimitExceeded) || out != nil {
			t.Fatalf("over-cap items export = %q, err %v, want nil + ErrLimitExceeded", out, err)
		}
	})

	t.Run("close_expired_orders_releases_stock", func(t *testing.T) {
		b := setup(t)
		b.fake.seedProduct("credits-100", 10, true, 1000000)
		old := b.fake.seedOrder("order-old", "u1", "credits-100", "pending", b.fake.now.Add(-31*time.Minute))
		fresh := b.fake.seedOrder("order-fresh", "u1", "credits-100", "pending", b.fake.now.Add(-5*time.Minute))

		closed, err := b.main.CloseExpiredOrders(ctx, b.fake.now, 32)
		if err != nil {
			t.Fatalf("close expired: %v", err)
		}
		if closed != 1 {
			t.Fatalf("closed = %d, want 1", closed)
		}
		oldRow, err := b.fake.Find(ctx, "testpay", old.ProviderOrderID)
		if err != nil || oldRow.Status != "closed" {
			t.Fatalf("old = %+v, err %v, want closed", oldRow, err)
		}
		freshRow, err := b.fake.Find(ctx, "testpay", fresh.ProviderOrderID)
		if err != nil || freshRow.Status != "pending" {
			t.Fatalf("fresh = %+v, err %v, want pending", freshRow, err)
		}
	})

	t.Run("channel_catalog_derived_from_manifests", func(t *testing.T) {
		b := setup(t)
		catalog, err := b.channelRead.ListChannelCatalog(ctx)
		if err != nil {
			t.Fatalf("catalog: %v", err)
		}
		want := map[string]bool{
			"alipay-page-pay": false, "wechat-native": false, "xunhupay-aggregate": false,
			"zhifufm-pay": false, "epay": false,
		}
		for _, entry := range catalog {
			if _, ok := want[entry.ID]; !ok {
				t.Fatalf("unexpected channel %q in catalog", entry.ID)
			}
			want[entry.ID] = true
			if len(entry.Fields) == 0 || len(entry.CheckoutModeOptions) == 0 || len(entry.SettlementCurrencies) == 0 {
				t.Fatalf("channel %q has no declarations: %+v", entry.ID, entry)
			}
			for _, field := range entry.Fields {
				if field.Value != "" || field.Configured {
					t.Fatalf("catalog field carried a value: %+v", field)
				}
			}
		}
		for id, seen := range want {
			if !seen {
				t.Fatalf("channel %q missing from catalog", id)
			}
		}
	})

	t.Run("channel_config_save_is_versioned_masked_and_audited", func(t *testing.T) {
		b := setup(t)
		view, err := b.channelWrite.SaveChannelConfig(ctx, "admin-1", "alipay-page-pay", api.ChannelConfigWrite{
			Enabled: false,
			Values: map[string]string{
				"publicBaseUrl": "https://shop.example", "appId": "app-1", "sellerId": "seller-1",
				"merchantPrivateKey": "super-secret-key", "alipayPublicKey": "alipay-public",
			},
		})
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		if view.Version != 1 || view.Status != "disabled" {
			t.Fatalf("view = %+v, want version 1 disabled", view)
		}
		for _, f := range view.Fields {
			if f.Secret && (f.Value != "" || !f.Configured) {
				t.Fatalf("secret field not masked: %+v", f)
			}
			if !f.Secret && f.Name == "appId" && f.Value != "app-1" {
				t.Fatalf("non-secret field = %+v", f)
			}
		}
		record, ok := b.fake.ConfigRecord("alipay-page-pay")
		if !ok || strings.Contains(record.ConfigCipher, "super-secret-key") {
			t.Fatalf("plaintext secret stored: %+v", record)
		}
		if record.ConfigDigest == "" {
			t.Fatal("empty digest")
		}
		if b.fake.audit.count() != 1 {
			t.Fatalf("audits = %d, want 1", b.fake.audit.count())
		}
		entry := b.fake.audit.last()
		if entry.Action != "payment.channel_config_save" || entry.ActorUserID != "admin-1" {
			t.Fatalf("audit = %+v", entry)
		}

		// A second save with an empty secret keeps the old value and appends a
		// new version; the digest stays stable.
		second, err := b.channelWrite.SaveChannelConfig(ctx, "admin-1", "alipay-page-pay", api.ChannelConfigWrite{
			Enabled: false,
			Values: map[string]string{
				"publicBaseUrl": "https://shop.example", "appId": "app-1", "sellerId": "seller-1",
				"merchantPrivateKey": "", "alipayPublicKey": "alipay-public",
			},
		})
		if err != nil {
			t.Fatalf("second save: %v", err)
		}
		if second.Version != 2 {
			t.Fatalf("second view = %+v, want version 2", second)
		}
		if b.fake.ConfigRecordDigest("alipay-page-pay") != record.ConfigDigest {
			t.Fatal("keep-old secret changed the plaintext digest")
		}

		// The masked read agrees with the write.
		got, err := b.channelRead.GetChannelConfig(ctx, "alipay-page-pay")
		if err != nil || got.Version != 2 || got.Status != "disabled" {
			t.Fatalf("get = %+v, err %v", got, err)
		}
	})

	t.Run("channel_enable_requires_configured_fields_and_actor", func(t *testing.T) {
		b := setup(t)
		if _, err := b.channelWrite.EnableChannel(ctx, "admin-1", "alipay-page-pay", true); !errors.Is(err, api.ErrChannelNotFound) {
			t.Fatalf("enable unconfigured err = %v, want ErrChannelNotFound", err)
		}
		if _, err := b.channelWrite.EnableChannel(ctx, "", "alipay-page-pay", true); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("empty actor err = %v, want ErrConfigInvalid", err)
		}
		// A partial save (one required field missing) must be refused.
		if _, err := b.channelWrite.SaveChannelConfig(ctx, "admin-1", "alipay-page-pay", api.ChannelConfigWrite{
			Values: map[string]string{"appId": "app-1"},
		}); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("partial save err = %v, want ErrConfigInvalid", err)
		}
		if b.fake.ChannelConfigCount() != 0 {
			t.Fatal("a refused config write persisted a row")
		}
	})

	t.Run("channel_probe_fails_closed_without_a_prober", func(t *testing.T) {
		fake := newMemory()
		deps := fake.deps()
		deps.Prober = nil
		built, err := newPayment(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		write, ok := any(built).(api.AdminChannelWrite)
		if !ok {
			t.Fatalf("%T does not implement api.AdminChannelWrite", built)
		}
		if _, err := write.ProbeChannel(ctx, "admin-1", "alipay-page-pay"); !errors.Is(err, api.ErrGatewayUnavailable) {
			t.Fatalf("nil prober err = %v, want ErrGatewayUnavailable", err)
		}
	})

	t.Run("settings_validation_and_audit", func(t *testing.T) {
		b := setup(t)
		if _, err := b.channelWrite.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
			DefaultCurrency: "EUR", USDCNYRateMicros: 1000000,
		}); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("bad currency err = %v, want ErrConfigInvalid", err)
		}
		if _, err := b.channelWrite.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
			DefaultCurrency: "CNY", USDCNYRateMicros: 0,
		}); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("zero rate err = %v, want ErrConfigInvalid", err)
		}
		stored, err := b.channelWrite.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
			DefaultCurrency: "CNY", USDCNYRateMicros: 7000000,
		})
		if err != nil || stored.USDCNYRateMicros != 7000000 || stored.UpdatedBy != "admin-1" {
			t.Fatalf("settings = %+v, err %v", stored, err)
		}
		got, err := b.channelRead.GetPaymentSettings(ctx)
		if err != nil || got.DefaultCurrency != "CNY" {
			t.Fatalf("get settings = %+v, err %v", got, err)
		}
		entry := b.fake.audit.last()
		if entry.Action != "payment.settings_update" {
			t.Fatalf("audit = %+v", entry)
		}
	})

	t.Run("product_writes_validate_and_audit", func(t *testing.T) {
		b := setup(t)
		if _, err := b.productWrite.CreateProduct(ctx, "admin-1", api.Product{}); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("empty product err = %v, want ErrConfigInvalid", err)
		}
		created, err := b.productWrite.CreateProduct(ctx, "admin-1", api.Product{
			Name: "100 credits", PriceCents: 100, Currency: "CNY", Stock: 10,
			Microcredits: 1000000,
		})
		if err != nil || created.ID == "" {
			t.Fatalf("create = %+v, err %v", created, err)
		}
		updated, err := b.productWrite.ActivateProduct(ctx, "admin-1", created.ID, false)
		if err != nil || updated.Active {
			t.Fatalf("set active = %+v, err %v", updated, err)
		}
		if _, err := b.productWrite.UpdateProduct(ctx, "admin-1", api.Product{Name: "no id"}); !errors.Is(err, api.ErrConfigInvalid) {
			t.Fatalf("update without id err = %v, want ErrConfigInvalid", err)
		}
		if b.fake.audit.count() != 2 {
			t.Fatalf("audits = %d, want 2 (create + active)", b.fake.audit.count())
		}
	})
}
