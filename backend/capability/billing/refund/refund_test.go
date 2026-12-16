package refund

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// fake is a zero-IO implementation of the four refund ports.
type fake struct {
	mu          sync.Mutex
	now         time.Time
	orders      map[string]api.Order
	facts       map[string]api.Incident
	backoff     map[string]backoffState
	applied     []api.Order
	refundErr   error
	scanErr     error
	refundDone  int
	refundKeys  []string
	refundDelay time.Duration
	scanLimits  []int
}

type backoffState struct {
	until   time.Time
	attempt int
}

func newFake() *fake {
	return &fake{
		now:     time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		orders:  map[string]api.Order{},
		facts:   map[string]api.Incident{},
		backoff: map[string]backoffState{},
	}
}

func (f *fake) Get(_ context.Context, orderID string) (api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orders[orderID], nil
}

func (f *fake) Scan(_ context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.scanErr != nil {
		return nil, f.scanErr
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

func (f *fake) ScanCreatedBefore(_ context.Context, statuses []string, beforeCreatedAt time.Time, beforeID string, limit int) ([]api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scanLimits = append(f.scanLimits, limit)
	if f.scanErr != nil {
		return nil, f.scanErr
	}
	out := make([]api.Order, 0, len(f.orders))
	for _, row := range f.orders {
		if !contains(statuses, row.Status) {
			continue
		}
		if !beforeCreatedAt.IsZero() {
			if row.CreatedAt.After(beforeCreatedAt) {
				continue
			}
			if row.CreatedAt.Equal(beforeCreatedAt) && row.ID >= beforeID {
				continue
			}
		}
		out = append(out, row)
	}
	sortByCreated(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fake) Refund(ctx context.Context, orderID string, amount big.Int, _, _, idempotencyKey string) (api.Order, error) {
	if f.refundDelay > 0 {
		select {
		case <-time.After(f.refundDelay):
		case <-ctx.Done():
			return api.Order{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refundErr != nil {
		return api.Order{}, f.refundErr
	}
	f.refundKeys = append(f.refundKeys, idempotencyKey)
	order := f.orders[orderID]
	order.RefundedMicrocredits.Add(&order.RefundedMicrocredits, &amount)
	order.Status = "refunded"
	f.orders[orderID] = order
	f.applied = append(f.applied, order)
	f.refundDone++
	return order, nil
}

func (f *fake) Load(_ context.Context, key string) (time.Time, int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.backoff[key]
	return row.until, row.attempt, ok, nil
}

func (f *fake) Store(_ context.Context, key string, until time.Time, attempt int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.backoff[key] = backoffState{until: until, attempt: attempt}
	return nil
}

func (f *fake) Clear(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.backoff, key)
	return nil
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

func sortByCreated(rows []api.Order) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			before := rows[j-1]
			after := rows[j]
			if after.CreatedAt.After(before.CreatedAt) || (after.CreatedAt.Equal(before.CreatedAt) && after.ID > before.ID) {
				rows[j], rows[j-1] = rows[j-1], rows[j]
				continue
			}
			break
		}
	}
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func newRefund(t *testing.T, thresholds func(string) api.Thresholds) (*T, *fake) {
	return newRefundWithTimeout(t, thresholds, 0)
}

func newRefundWithTimeout(t *testing.T, thresholds func(string) api.Thresholds, timeout time.Duration) (*T, *fake) {
	t.Helper()
	f := newFake()
	inner, err := New(Deps{
		Orders:    f,
		Inspector: f,
		Refunds:   f,
		Backoff:   f,
		Facts: func(_ context.Context, ids []string) ([]api.Incident, error) {
			out := make([]api.Incident, 0, len(ids))
			for _, id := range ids {
				if incident, ok := f.facts[id]; ok {
					out = append(out, incident)
				}
			}
			return out, nil
		},
		Now:        func() time.Time { return f.now },
		Thresholds: thresholds,
		Timeout:    timeout,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, f
}

// seed places one in-flight order and the evidence behind it.
func seed(f *fake, id string, age time.Duration, status string) {
	f.orders[id] = api.Order{
		ID:                   id,
		UserID:               "u1",
		Capability:           "video",
		Status:               status,
		UpdatedAt:            f.now.Add(-age),
		CreatedAt:            f.now.Add(-age),
		ReservedMicrocredits: bigOf(500),
		ActualMicrocredits:   bigOf(100),
	}
	f.facts[id] = api.Incident{OrderID: id, TaskStatus: "failed"}
}

// TestScan_PicksOnlyOrdersPastTheAutoRefundCutoff is the 15m/40m gate: a
// 39m59s order is visible to the patrol but never to the refund scan.
func TestScan_PicksOnlyOrdersPastTheAutoRefundCutoff(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "fifteen", 15*time.Minute, "running")
	seed(f, "almost", 39*time.Minute+59*time.Second, "running")
	seed(f, "cutoff", 40*time.Minute, "running")

	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if result.Scanned != 3 {
		t.Fatalf("scanned = %d, want 3", result.Scanned)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("candidates = %d, want only the 40m order: %+v", len(result.Candidates), result.Candidates)
	}
	candidate := result.Candidates[0]
	if candidate.OrderID != "cutoff" {
		t.Fatalf("candidate = %s, want cutoff", candidate.OrderID)
	}
	// reserved 500 - actual 100 = 400 released.
	if candidate.Microcredits.Int64() != 400 {
		t.Fatalf("candidate amount = %s, want 400", candidate.Microcredits.String())
	}
}

// TestScan_FollowsThePerCapabilityCutoff proves the cutoff is injected.
func TestScan_FollowsThePerCapabilityCutoff(t *testing.T) {
	thresholds := func(capability string) api.Thresholds {
		if capability == "video" {
			return api.Thresholds{AutoRefundCutoff: 60 * time.Minute}
		}
		return api.Thresholds{}
	}
	inner, f := newRefund(t, thresholds)
	seed(f, "forty", 40*time.Minute, "running")
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("the 60m capability override was ignored: %+v", result.Candidates)
	}
}

// TestScan_RequiresFailureEvidenceAndNoMediaRecovery is the eligibility rule.
func TestScan_RequiresFailureEvidenceAndNoMediaRecovery(t *testing.T) {
	cases := []struct {
		name     string
		incident api.Incident
		want     bool
	}{
		{"failed without media", api.Incident{TaskStatus: "failed"}, true},
		{"canceled without media", api.Incident{TaskStatus: "canceled"}, true},
		{"failed with restored media", api.Incident{TaskStatus: "failed", MediaRestored: true}, false},
		{"succeeded", api.Incident{TaskStatus: "succeeded"}, false},
		{"unknown task", api.Incident{TaskStatus: "unknown"}, false},
		{"absent evidence", api.Incident{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inner, f := newRefund(t, nil)
			seed(f, "o1", 60*time.Minute, "running")
			if tc.name != "absent evidence" {
				tc.incident.OrderID = "o1"
				f.facts["o1"] = tc.incident
			} else {
				delete(f.facts, "o1")
			}
			result, err := inner.Scan(context.Background(), f.now)
			if err != nil {
				t.Fatalf("scan: %v", err)
			}
			if got := len(result.Candidates) == 1; got != tc.want {
				t.Fatalf("candidate = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestScan_SkipsOrdersInBackoff keeps the retry state in the injected KV.
func TestScan_SkipsOrdersInBackoff(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	f.backoff["bashart:billing:refund_backoff:o1"] = backoffState{until: f.now.Add(10 * time.Minute)}
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("a backing-off order was selected: %+v", result.Candidates)
	}
	f.backoff["bashart:billing:refund_backoff:o1"] = backoffState{until: f.now.Add(-time.Minute)}
	result, _ = inner.Scan(context.Background(), f.now)
	if len(result.Candidates) != 1 {
		t.Fatalf("an expired backoff still blocked the order")
	}
}

// TestScan_SkipsOrdersWithoutARemainder keeps a settled order out.
func TestScan_SkipsOrdersWithoutARemainder(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	order := f.orders["o1"]
	order.ActualMicrocredits = bigOf(500)
	f.orders["o1"] = order
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("a fully consumed order was selected")
	}
}

// TestRefund_RecordsExponentialBackoffOnFailure is the retry window.
func TestRefund_RecordsExponentialBackoffOnFailure(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	f.refundErr = errors.New("provider down")
	request := Request{OrderID: "o1", Microcredits: bigOf(400), ActorUserID: "ops", Reason: "auto"}
	if err := inner.Refund(context.Background(), request); err == nil {
		t.Fatal("a failed refund was reported as success")
	}
	until, attempt, found, _ := f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if !found || attempt != 1 || until != f.now.Add(2*time.Minute) {
		t.Fatalf("first backoff = %v, attempt=%d, found=%v", until, attempt, found)
	}
	// A second failure doubles the window: 2m -> 4m.
	later := f.now.Add(5 * time.Second)
	f.mu.Lock()
	f.now = later
	f.mu.Unlock()
	if err := inner.Refund(context.Background(), request); err == nil {
		t.Fatal("a failed refund was reported as success")
	}
	until, attempt, _, _ = f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if attempt != 2 || until != later.Add(4*time.Minute) {
		t.Fatalf("doubled backoff = %v, attempt=%d, want %v attempt 2", until, attempt, later.Add(4*time.Minute))
	}
	// Once the window has elapsed the persisted attempt count continues: the
	// third failure is 8m, not a reset to the 2m base.
	recovered := until.Add(10 * time.Second)
	f.mu.Lock()
	f.now = recovered
	f.mu.Unlock()
	if err := inner.Refund(context.Background(), request); err == nil {
		t.Fatal("a failed refund was reported as success")
	}
	until, attempt, _, _ = f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if attempt != 3 || until != recovered.Add(8*time.Minute) {
		t.Fatalf("continued backoff = %v, attempt=%d, want %v attempt 3", until, attempt, recovered.Add(8*time.Minute))
	}
	if got := len(f.applied); got != 0 {
		t.Fatalf("a failed refund reached the order: %d", got)
	}
}

// TestRefund_ClearsTheBackoffOnSuccess keeps a healthy order retryable.
func TestRefund_ClearsTheBackoffOnSuccess(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	f.backoff["bashart:billing:refund_backoff:o1"] = backoffState{until: f.now.Add(time.Minute)}
	request := Request{OrderID: "o1", Microcredits: bigOf(400), ActorUserID: "ops"}
	if err := inner.Refund(context.Background(), request); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if _, _, found, _ := f.Load(context.Background(), "bashart:billing:refund_backoff:o1"); found {
		t.Fatal("backoff survived a successful refund")
	}
	// The automatic refund uses the order's stable key instead of an empty
	// one, so a retried scan cannot refund the same order twice.
	if len(f.refundKeys) != 1 || f.refundKeys[0] != "auto:o1" {
		t.Fatalf("auto refund keys = %v, want [auto:o1]", f.refundKeys)
	}
}

// TestRefund_PassesCallerKeyAndDefaultsToTheAutoKey pins the idempotency key
// contract of the refund facade: an explicit key reaches the order manager
// unchanged, and an absent one falls back to the stable automatic key.
func TestRefund_PassesCallerKeyAndDefaultsToTheAutoKey(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	seed(f, "o2", 60*time.Minute, "uncertain")
	explicit := Request{OrderID: "o1", Microcredits: bigOf(400), ActorUserID: "ops", Reason: "manual", IdempotencyKey: " refund-key-1 "}
	if err := inner.Refund(context.Background(), explicit); err != nil {
		t.Fatalf("explicit-key refund: %v", err)
	}
	auto := Request{OrderID: "o2", Microcredits: bigOf(400), ActorUserID: "ops"}
	if err := inner.Refund(context.Background(), auto); err != nil {
		t.Fatalf("auto refund: %v", err)
	}
	if len(f.refundKeys) != 2 || f.refundKeys[0] != "refund-key-1" || f.refundKeys[1] != "auto:o2" {
		t.Fatalf("forwarded refund keys = %v, want [refund-key-1 auto:o2]", f.refundKeys)
	}
}

// TestRefund_RejectsAnAmountAboveTheRemainingHold keeps the cap.
func TestRefund_RejectsAnAmountAboveTheRemainingHold(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	if err := inner.Refund(context.Background(), Request{OrderID: "o1", Microcredits: bigOf(401)}); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("want ErrRefundExceeds, got %v", err)
	}
	if got := len(f.applied); got != 0 {
		t.Fatalf("an over-refund reached the order: %d", got)
	}
	if err := inner.Refund(context.Background(), Request{OrderID: "missing", Microcredits: bigOf(1)}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// TestNew_RequiresPorts proves the constructor fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Orders: newFake(), Inspector: newFake(), Refunds: newFake()}); err == nil {
		t.Fatal("missing backoff accepted")
	}
}

// TestScan_OnlyRunningWaits40m is the D3 clock matrix on the running status:
// only an order untouched for the full AutoRefundCutoff is eligible.
func TestScan_OnlyRunningWaits40m(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "fifteen", 15*time.Minute, "running")
	seed(f, "almost", 39*time.Minute+59*time.Second, "running")
	seed(f, "cutoff", 40*time.Minute, "running")
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if result.Scanned != 3 {
		t.Fatalf("scanned = %d, want 3", result.Scanned)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].OrderID != "cutoff" {
		t.Fatalf("candidates = %+v, want only the 40m running order", result.Candidates)
	}
}

// TestScan_UsesAutoRefundSwitch proves the operations switch suppresses every
// candidate and that the next scan re-reads the resolver.
func TestScan_UsesAutoRefundSwitch(t *testing.T) {
	enabled := false
	thresholds := func(string) api.Thresholds {
		return api.Thresholds{AutoRefundDisabled: !enabled}
	}
	inner, f := newRefund(t, thresholds)
	seed(f, "o1", 60*time.Minute, "running")
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("a disabled switch still selected %+v", result.Candidates)
	}
	enabled = true
	result, err = inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan after enabling: %v", err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].OrderID != "o1" {
		t.Fatalf("enabled scan candidates = %+v, want o1", result.Candidates)
	}
}

// TestScan_IncidentExclusions is the D3 evidence matrix: failed/cancelled work
// with no media recovery, no result-persistence failure and no provider success
// is refundable; every exclusion blocks it.
func TestScan_IncidentExclusions(t *testing.T) {
	cases := []struct {
		name     string
		incident api.Incident
		want     bool
	}{
		{"failed", api.Incident{TaskStatus: "failed"}, true},
		{"canceled", api.Incident{TaskStatus: "canceled"}, true},
		{"cancelled spelling", api.Incident{TaskStatus: "Cancelled"}, true},
		{"media restored", api.Incident{TaskStatus: "failed", MediaRestored: true}, false},
		{"result persistence failed", api.Incident{TaskStatus: "failed", ResultPersistenceFailed: true}, false},
		{"provider succeeded", api.Incident{TaskStatus: "failed", ProviderSucceeded: true}, false},
		{"succeeded", api.Incident{TaskStatus: "succeeded"}, false},
		{"absent", api.Incident{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inner, f := newRefund(t, nil)
			seed(f, "o1", 60*time.Minute, "running")
			if tc.name == "absent" {
				delete(f.facts, "o1")
			} else {
				tc.incident.OrderID = "o1"
				f.facts["o1"] = tc.incident
			}
			result, err := inner.Scan(context.Background(), f.now)
			if err != nil {
				t.Fatalf("scan: %v", err)
			}
			if got := len(result.Candidates) == 1; got != tc.want {
				t.Fatalf("candidate = %v, want %v (%+v)", got, tc.want, result.Candidates)
			}
		})
	}
}

// TestScan_ReservedUncertainNeedNoCutoff pins the D3 status difference: a
// reserved or uncertain order with failure evidence is eligible immediately,
// while a fresh running order still waits for the cutoff.
func TestScan_ReservedUncertainNeedNoCutoff(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "reserved", time.Second, "reserved")
	seed(f, "uncertain", time.Second, "uncertain")
	seed(f, "running", time.Second, "running")
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %+v, want reserved + uncertain only", result.Candidates)
	}
	got := map[string]bool{}
	for _, candidate := range result.Candidates {
		got[candidate.OrderID] = true
	}
	if !got["reserved"] || !got["uncertain"] || got["running"] {
		t.Fatalf("candidate set = %v, want reserved and uncertain", got)
	}
}

// TestScan_CursorDoesNotStarve proves the scan pages by (created_at, id) in
// 100-row pages until exhaustion: the only eligible order is older than the
// newest 200 ineligible ones and is still found.
func TestScan_CursorDoesNotStarve(t *testing.T) {
	inner, f := newRefund(t, nil)
	const total = 205
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("o-%03d", i)
		created := f.now.Add(-time.Hour - time.Duration(i)*time.Second)
		f.orders[id] = api.Order{
			ID:                   id,
			UserID:               "u1",
			Capability:           "video",
			Status:               "running",
			CreatedAt:            created,
			UpdatedAt:            created,
			ReservedMicrocredits: bigOf(500),
		}
		if i == total-1 {
			f.facts[id] = api.Incident{OrderID: id, TaskStatus: "failed"}
		}
	}
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if result.Scanned != total {
		t.Fatalf("scanned = %d, want %d (all pages)", result.Scanned, total)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].OrderID != "o-204" {
		t.Fatalf("candidates = %+v, want the oldest eligible order o-204", result.Candidates)
	}
	if len(f.scanLimits) != 3 {
		t.Fatalf("scan pages = %d (%v), want 3 pages of 100", len(f.scanLimits), f.scanLimits)
	}
	for _, limit := range f.scanLimits {
		if limit != 100 {
			t.Fatalf("page limit = %d, want 100", limit)
		}
	}
}

// TestRefund_AppliesTheInjectedTimeout bounds one refund attempt and still
// persists the first backoff attempt after a timeout.
func TestRefund_AppliesTheInjectedTimeout(t *testing.T) {
	inner, f := newRefundWithTimeout(t, nil, 20*time.Millisecond)
	seed(f, "o1", 60*time.Minute, "running")
	f.refundDelay = 300 * time.Millisecond
	started := time.Now()
	err := inner.Refund(context.Background(), Request{OrderID: "o1", Microcredits: bigOf(400), ActorUserID: "ops"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("refund attempt took %v, want it bounded near 20ms", elapsed)
	}
	until, attempt, found, _ := f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if !found || attempt != 1 || until != f.now.Add(2*time.Minute) {
		t.Fatalf("backoff after timeout = until %v attempt %d found %v, want %v attempt 1", until, attempt, found, f.now.Add(2*time.Minute))
	}
	if len(f.applied) != 0 {
		t.Fatalf("a timed-out refund reached the order: %d", len(f.applied))
	}
}
