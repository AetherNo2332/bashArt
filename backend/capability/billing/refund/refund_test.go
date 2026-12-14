package refund

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// fake is a zero-IO implementation of the four refund ports.
type fake struct {
	mu         sync.Mutex
	now        time.Time
	orders     map[string]api.Order
	facts      map[string]api.Incident
	backoff    map[string]time.Time
	applied    []api.Order
	refundErr  error
	scanErr    error
	refundDone int
}

func newFake() *fake {
	return &fake{
		now:     time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		orders:  map[string]api.Order{},
		facts:   map[string]api.Incident{},
		backoff: map[string]time.Time{},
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

func (f *fake) Refund(_ context.Context, orderID string, amount big.Int, _, _ string) (api.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refundErr != nil {
		return api.Order{}, f.refundErr
	}
	order := f.orders[orderID]
	order.RefundedMicrocredits.Add(&order.RefundedMicrocredits, &amount)
	order.Status = "refunded"
	f.orders[orderID] = order
	f.applied = append(f.applied, order)
	f.refundDone++
	return order, nil
}

func (f *fake) Load(_ context.Context, key string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	until, ok := f.backoff[key]
	return until, ok, nil
}

func (f *fake) Store(_ context.Context, key string, until time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.backoff[key] = until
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

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func newRefund(t *testing.T, thresholds func(string) api.Thresholds) (*T, *fake) {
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
	f.backoff["bashart:billing:refund_backoff:o1"] = f.now.Add(10 * time.Minute)
	result, err := inner.Scan(context.Background(), f.now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("a backing-off order was selected: %+v", result.Candidates)
	}
	f.backoff["bashart:billing:refund_backoff:o1"] = f.now.Add(-time.Minute)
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
	until, found, _ := f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if !found || until != f.now.Add(30*time.Second) {
		t.Fatalf("first backoff = %v, found=%v", until, found)
	}
	// A second failure inside the window doubles the remaining time.
	later := f.now.Add(5 * time.Second)
	f.mu.Lock()
	f.now = later
	f.mu.Unlock()
	if err := inner.Refund(context.Background(), request); err == nil {
		t.Fatal("a failed refund was reported as success")
	}
	until, _, _ = f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if until != later.Add(50*time.Second) {
		t.Fatalf("doubled backoff = %v, want %v", until, later.Add(50*time.Second))
	}
	// Once the window has elapsed the retry starts over from the base delay.
	recovered := until.Add(10 * time.Second)
	f.mu.Lock()
	f.now = recovered
	f.mu.Unlock()
	if err := inner.Refund(context.Background(), request); err == nil {
		t.Fatal("a failed refund was reported as success")
	}
	until, _, _ = f.Load(context.Background(), "bashart:billing:refund_backoff:o1")
	if until != recovered.Add(30*time.Second) {
		t.Fatalf("reset backoff = %v, want %v", until, recovered.Add(30*time.Second))
	}
	if got := len(f.applied); got != 0 {
		t.Fatalf("a failed refund reached the order: %d", got)
	}
}

// TestRefund_ClearsTheBackoffOnSuccess keeps a healthy order retryable.
func TestRefund_ClearsTheBackoffOnSuccess(t *testing.T) {
	inner, f := newRefund(t, nil)
	seed(f, "o1", 60*time.Minute, "running")
	f.backoff["bashart:billing:refund_backoff:o1"] = f.now.Add(time.Minute)
	request := Request{OrderID: "o1", Microcredits: bigOf(400), ActorUserID: "ops"}
	if err := inner.Refund(context.Background(), request); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if _, found, _ := f.Load(context.Background(), "bashart:billing:refund_backoff:o1"); found {
		t.Fatal("backoff survived a successful refund")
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
