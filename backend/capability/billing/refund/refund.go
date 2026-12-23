// axis: billing.refund | root: Candidate

// Package refund enforces the automatic refund rule: which in-flight order is
// allowed to be released, when, and how a failed attempt is retried with a
// backoff that lives in the injected KV rather than in a process map.
package refund

import (
	"context"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/refund/internal"
)

// orders reads the order a refund applies to.
type orders interface {
	Get(ctx context.Context, orderID string) (api.Order, error)
}

// inspector is the read-only seam for the scan: the in-flight orders, paged by
// the explicit (created_at, id) cursor.
type inspector interface {
	ScanCreatedBefore(ctx context.Context, statuses []string, beforeCreatedAt time.Time, beforeID string, limit int) ([]api.Order, error)
}

// refunds applies the refund transition to an order (the order package owns the
// state machine; the refund package owns the eligibility rule).
type refunds interface {
	Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason, idempotencyKey string) (api.Order, error)
}

// backoff is the retry state seam. It must behave like Redis `SET key value EX
// ttl`, so a second instance makes the same decision as the first.
type backoff interface {
	Load(ctx context.Context, key string) (until time.Time, attempt int, found bool, err error)
	Store(ctx context.Context, key string, until time.Time, attempt int) error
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
	// Timeout bounds one refund attempt (the order read, eligibility check and
	// refund transition). Zero means DefaultSingleTimeout (5s).
	Timeout time.Duration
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
	timeout    time.Duration
}

// defaultSingleTimeout is the per-order attempt budget when Deps.Timeout is
// zero.
const defaultSingleTimeout = 5 * time.Second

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
	// IdempotencyKey is the caller's whole-refund key. Empty means the
	// automatic key for this order ("auto:<orderID>"): the scan retries one
	// order with the same key, so a retried automatic refund can never move the
	// ledger twice.
	IdempotencyKey string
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
		timeout:    deps.Timeout,
	}, nil
}

// Scan selects the orders that are old enough, whose work failed or was
// canceled, that carry no media recovery evidence, are not backing off and
// still hold credits. It pages the in-flight set by (created_at, id), 100 rows
// per page, until the page is exhausted: every row, including ineligible and
// backing-off ones, advances the cursor, so a candidate older than the newest
// page is never starved. reserved/uncertain need no minimum age; running needs
// the capability's AutoRefundCutoff.
func (t *T) Scan(ctx context.Context, now time.Time) (ScanResult, error) {
	result := ScanResult{Candidates: make([]Candidate, 0)}
	var (
		cursorAt time.Time
		cursorID string
	)
	// Resolve one capability's clocks and switch once per scan: the assembly
	// resolver reads the live policysettings switch, and a page of 100 rows must
	// not turn one scan into 100 policy reads.
	resolved := map[string]api.Thresholds{}
	thresholdsFor := func(capability string) api.Thresholds {
		if thresholds, ok := resolved[capability]; ok {
			return thresholds
		}
		thresholds := internal.Thresholds(t.thresholds, capability)
		resolved[capability] = thresholds
		return thresholds
	}
	for {
		rows, err := t.inspector.ScanCreatedBefore(ctx, internal.InFlightStatuses(), cursorAt, cursorID, internal.ScanPageSize)
		if err != nil {
			return ScanResult{}, internal.StoreError(err)
		}
		if len(rows) == 0 {
			break
		}
		result.Scanned += len(rows)

		// The clock and the switch are per capability. Only orders that pass
		// the D3 status/age gate need the task evidence lookup.
		candidates := make([]api.Order, 0, len(rows))
		for _, row := range rows {
			thresholds := thresholdsFor(row.Capability)
			if internal.Eligible(row.Status, row.UpdatedAt, now, thresholds) {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) > 0 {
			ids := make([]string, 0, len(candidates))
			for _, row := range candidates {
				ids = append(ids, row.ID)
			}
			incidents, err := t.facts(ctx, ids)
			if err != nil {
				return ScanResult{}, internal.StoreError(err)
			}
			// Per-call join of the evidence. Retry state lives in the injected
			// Backoff port, never in a process map.
			evidenced := make(map[string]api.Incident, len(incidents))
			for _, incident := range incidents {
				evidenced[incident.OrderID] = incident
			}
			for _, row := range candidates {
				if !internal.Recoverable(evidenced[row.ID]) {
					continue
				}
				remaining := internal.Remaining(row)
				if remaining.Sign() <= 0 {
					continue
				}
				key := internal.BackoffKey(row.ID)
				until, _, found, err := t.backoff.Load(ctx, key)
				if err != nil {
					return ScanResult{}, internal.StoreError(err)
				}
				if found && until.After(now) {
					continue
				}
				result.Candidates = append(result.Candidates, Candidate{
					OrderID:      row.ID,
					Microcredits: *remaining,
					Age:          now.Sub(row.UpdatedAt),
				})
			}
		}

		last := rows[len(rows)-1]
		cursorAt, cursorID = last.CreatedAt, last.ID
		if len(rows) < internal.ScanPageSize {
			break
		}
	}
	return result, nil
}

// Refund applies one release and records the retry backoff when it fails. The
// attempt (order read, cap check and refund transition) is bounded by the
// injected per-order timeout; the backoff write uses the caller's context so a
// timed-out attempt still records its next retry.
func (t *T) Refund(ctx context.Context, req Request) error {
	if err := internal.ValidateRequest(req.OrderID, req.Microcredits); err != nil {
		return err
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key = internal.AutoRefundKey(req.OrderID)
	}
	timeout := t.timeout
	if timeout <= 0 {
		timeout = defaultSingleTimeout
	}
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	current, err := t.orders.Get(attemptCtx, req.OrderID)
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
	if _, err := t.refunds.Refund(attemptCtx, req.OrderID, req.Microcredits, req.ActorUserID, req.Reason, key); err != nil {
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
	_, attempt, found, err := t.backoff.Load(ctx, key)
	if err != nil {
		return
	}
	if !found {
		attempt = 0
	}
	next := attempt + 1
	_ = t.backoff.Store(ctx, key, now.Add(internal.Backoff(next)), next)
}
