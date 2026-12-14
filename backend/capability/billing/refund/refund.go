// Package refund owns the automatic refund rule: which in-flight order is
// allowed to be released, when, and how a failed attempt is retried with a
// backoff that lives in the injected KV rather than in a process map.
package refund

import (
	"context"
	"math/big"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/refund/internal"
)

// orders reads the order a refund applies to.
type orders interface {
	Get(ctx context.Context, orderID string) (api.Order, error)
}

// inspector is the read-only seam for the scan: the in-flight orders.
type inspector interface {
	Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error)
}

// refunds applies the refund transition to an order (the order package owns the
// state machine; the refund package owns the eligibility rule).
type refunds interface {
	Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason string) (api.Order, error)
}

// backoff is the retry state seam. It must behave like Redis `SET key value EX
// ttl`, so a second instance makes the same decision as the first.
type backoff interface {
	Load(ctx context.Context, key string) (time.Time, bool, error)
	Store(ctx context.Context, key string, until time.Time) error
	Clear(ctx context.Context, key string) error
}

// Deps is the refund's own dependency statement.
type Deps struct {
	Orders    orders
	Inspector inspector
	Refunds   refunds
	Backoff   backoff
	// Facts reports the task/media evidence behind the orders. It is a
	// function, not a port: billing only reads task state, it never writes it.
	Facts      func(ctx context.Context, orderIDs []string) ([]api.Incident, error)
	Now        func() time.Time
	Thresholds func(capability string) api.Thresholds
}

// T is the refund facade.
type T struct {
	orders     orders
	inspector  inspector
	refunds    refunds
	backoff    backoff
	facts      func(ctx context.Context, orderIDs []string) ([]api.Incident, error)
	now        func() time.Time
	thresholds func(capability string) api.Thresholds
}

// Candidate is one order the scan proposes to release.
type Candidate struct {
	OrderID      string
	Microcredits big.Int
	Age          time.Duration
}

// ScanResult is the scan answer: how many orders were looked at and which ones
// may be refunded now.
type ScanResult struct {
	Scanned    int
	Candidates []Candidate
}

// Request is one refund to apply.
type Request struct {
	OrderID      string
	Microcredits big.Int
	ActorUserID  string
	Reason       string
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Orders == nil || deps.Inspector == nil || deps.Refunds == nil || deps.Backoff == nil {
		return nil, internal.Invalid("refund: Deps.Orders, Deps.Inspector, Deps.Refunds and Deps.Backoff are required")
	}
	if deps.Now == nil {
		return nil, internal.Invalid("refund: Deps.Now is required")
	}
	if deps.Facts == nil {
		return nil, internal.Invalid("refund: Deps.Facts is required")
	}
	return &T{
		orders:     deps.Orders,
		inspector:  deps.Inspector,
		refunds:    deps.Refunds,
		backoff:    deps.Backoff,
		facts:      deps.Facts,
		now:        deps.Now,
		thresholds: deps.Thresholds,
	}, nil
}

// Scan selects the orders that are old enough, whose work failed or was
// canceled, that carry no media recovery evidence, are not backing off and
// still hold credits.
func (t *T) Scan(ctx context.Context, now time.Time) (ScanResult, error) {
	rows, err := t.inspector.Scan(ctx, internal.InFlightStatuses(), now, internal.MaxScan)
	if err != nil {
		return ScanResult{}, internal.StoreError(err)
	}
	result := ScanResult{Scanned: len(rows), Candidates: make([]Candidate, 0, len(rows))}
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	incidents, err := t.facts(ctx, ids)
	if err != nil {
		return ScanResult{}, internal.StoreError(err)
	}
	// Per-call join of the evidence. Retry state lives in the injected Backoff
	// port, never in a process map.
	evidenced := make(map[string]api.Incident, len(incidents))
	for _, incident := range incidents {
		evidenced[incident.OrderID] = incident
	}
	for _, row := range rows {
		thresholds := internal.Thresholds(t.thresholds, row.Capability)
		age := now.Sub(row.UpdatedAt)
		if age < thresholds.AutoRefundCutoff {
			continue
		}
		if !internal.Recoverable(evidenced[row.ID]) {
			continue
		}
		remaining := internal.Remaining(row)
		if remaining.Sign() <= 0 {
			continue
		}
		key := internal.BackoffKey(row.ID)
		until, found, err := t.backoff.Load(ctx, key)
		if err != nil {
			return ScanResult{}, internal.StoreError(err)
		}
		if found && until.After(now) {
			continue
		}
		result.Candidates = append(result.Candidates, Candidate{
			OrderID:      row.ID,
			Microcredits: *remaining,
			Age:          age,
		})
	}
	return result, nil
}

// Refund applies one release and records the retry backoff when it fails.
func (t *T) Refund(ctx context.Context, req Request) error {
	if err := internal.ValidateRequest(req.OrderID, req.Microcredits); err != nil {
		return err
	}
	current, err := t.orders.Get(ctx, req.OrderID)
	if err != nil {
		return internal.StoreError(err)
	}
	if current.ID == "" {
		return internal.NotFound("refund: order %s does not exist", req.OrderID)
	}
	if err := internal.CheckCap(current, req.Microcredits); err != nil {
		return err
	}
	now := t.now().UTC()
	if _, err := t.refunds.Refund(ctx, req.OrderID, req.Microcredits, req.ActorUserID, req.Reason); err != nil {
		t.recordFailure(ctx, req.OrderID, now)
		return err
	}
	if err := t.backoff.Clear(ctx, internal.BackoffKey(req.OrderID)); err != nil {
		return internal.StoreError(err)
	}
	return nil
}

// recordFailure extends the retry window of one order. The error is folded into
// the caller's error: a failed backoff write must not hide the refund failure.
func (t *T) recordFailure(ctx context.Context, orderID string, now time.Time) {
	key := internal.BackoffKey(orderID)
	prior, found, err := t.backoff.Load(ctx, key)
	if err != nil {
		return
	}
	window := internal.Backoff(now, prior, found)
	_ = t.backoff.Store(ctx, key, now.Add(window))
}
