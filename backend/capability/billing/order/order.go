// Package order owns the billing order state machine
// (reserved | running | settled | refunded | uncertain) and the two operations
// clocks. An illegal transition is an error; the money movement that belongs to
// a transition is written through the ledger port in the same call.
package order

import (
	"context"
	"errors"
	"math/big"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/order/internal"
)

// BillingReviewStaleAfter is the default operations patrol clock: an order that
// has not moved for 15 minutes shows up in the patrol report.
const BillingReviewStaleAfter = 15 * time.Minute

// AutoRefundRunningCutoff is the default automatic refund clock: an order must
// be at least 40 minutes old before the refund scan may touch it.
const AutoRefundRunningCutoff = 40 * time.Minute

// orders is the order's own narrow persistence port (see api.Orders for the
// assembled implementation).
type orders interface {
	Insert(ctx context.Context, order api.Order) (api.Order, bool, error)
	Get(ctx context.Context, orderID string) (api.Order, error)
	Update(ctx context.Context, order api.Order, expectedStatus string) (api.Order, error)
}

// ledger is the balance-movement port. The order package never writes the
// ledger itself; it hands one entry to the single landing point.
type ledger interface {
	Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error)
	Account(ctx context.Context, userID string) (api.Account, error)
}

// inspector is the read-only seam used by the patrol.
type inspector interface {
	Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error)
}

// Deps is the order's own dependency statement.
type Deps struct {
	Orders     orders
	Ledger     ledger
	Inspector  inspector
	Now        func() time.Time
	NewID      func() (string, error)
	Thresholds func(capability string) api.Thresholds
}

// T is the order facade.
type T struct {
	orders     orders
	ledger     ledger
	inspector  inspector
	now        func() time.Time
	newID      func() (string, error)
	thresholds func(capability string) api.Thresholds
}

// Command is the single transition entry of the state machine. Kind is
// "reserve", "running", "settle", "refund" or "uncertain".
type Command struct {
	Kind                    string
	OrderID                 string
	UserID                  string
	Capability              string
	IdempotencyKey          string
	Microcredits            big.Int
	ChargeLimitSet          bool
	ChargeLimitMicrocredits big.Int
	MultiplierBPS           int64
	ProviderReqID           string
	ActorUserID             string
	Reason                  string
}

// ReviewStats is the operations patrol answer.
type ReviewStats struct {
	Count int
	Stale []api.Order
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Orders == nil || deps.Ledger == nil || deps.Inspector == nil {
		return nil, internal.Invalid("order: Deps.Orders, Deps.Ledger and Deps.Inspector are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("order: Deps.Now and Deps.NewID are required")
	}
	return &T{
		orders:     deps.Orders,
		ledger:     deps.Ledger,
		inspector:  deps.Inspector,
		now:        deps.Now,
		newID:      deps.NewID,
		thresholds: deps.Thresholds,
	}, nil
}

// Apply runs one guarded transition. Every branch is replay-safe: the same
// command twice returns the stored order and moves the balance once.
func (t *T) Apply(ctx context.Context, cmd Command) (api.Order, error) {
	switch cmd.Kind {
	case internal.KindReserve:
		return t.reserve(ctx, cmd)
	case internal.KindRunning:
		return t.markRunning(ctx, cmd)
	case internal.KindSettle:
		return t.settle(ctx, cmd)
	case internal.KindRefund:
		return t.refund(ctx, cmd)
	case internal.KindUncertain:
		return t.markUncertain(ctx, cmd)
	default:
		return api.Order{}, internal.Invalid("order: unknown command kind %q", cmd.Kind)
	}
}

// Refund releases part of the held remainder to available. It is the single
// refund application in the capability: the refund scan reaches it through the
// same method, so the cumulative cap has exactly one enforcement point.
func (t *T) Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason string) (api.Order, error) {
	return t.refund(ctx, Command{
		Kind:         internal.KindRefund,
		OrderID:      orderID,
		Microcredits: amountMicrocredits,
		ActorUserID:  actorUserID,
		Reason:       reason,
	})
}

// ReviewStale reports every in-flight order that crossed its capability's
// patrol clock. It is an alarm, not a refund filter.
func (t *T) ReviewStale(ctx context.Context, now time.Time) (ReviewStats, error) {
	rows, err := t.inspector.Scan(ctx, internal.InFlightStatuses(), now, internal.MaxScan)
	if err != nil {
		return ReviewStats{}, internal.StoreError(err)
	}
	stats := ReviewStats{Stale: make([]api.Order, 0, len(rows))}
	for _, row := range rows {
		thresholds := internal.Thresholds(t.thresholds, row.Capability)
		if internal.Stale(row, now, thresholds) {
			stats.Stale = append(stats.Stale, row)
		}
	}
	stats.Count = len(stats.Stale)
	return stats, nil
}

// reserve validates the balance, stores the order and places the hold.
func (t *T) reserve(ctx context.Context, cmd Command) (api.Order, error) {
	if err := internal.ValidateReserve(cmd.UserID, cmd.Capability, cmd.IdempotencyKey, cmd.Microcredits, cmd.ChargeLimitSet, cmd.ChargeLimitMicrocredits); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	account, err := t.ledger.Account(ctx, cmd.UserID)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if account.AvailableMicrocredits.Cmp(&cmd.Microcredits) < 0 {
		return api.Order{}, internal.Insufficient("order: available %s is below the requested %s",
			account.AvailableMicrocredits.String(), cmd.Microcredits.String())
	}
	id, err := t.newID()
	if err != nil {
		return api.Order{}, err
	}
	draft := api.Order{
		ID:             id,
		UserID:         cmd.UserID,
		Capability:     cmd.Capability,
		Status:         internal.StatusReserved,
		ChargeLimitSet: cmd.ChargeLimitSet,
		MultiplierBPS:  cmd.MultiplierBPS,
		IdempotencyKey: cmd.IdempotencyKey,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	draft.ReservedMicrocredits = cmd.Microcredits
	draft.ChargeLimitMicrocredits = cmd.ChargeLimitMicrocredits
	stored, created, err := t.orders.Insert(ctx, draft)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if !created {
		// Replay of the same (user, idempotency_key): the hold already exists.
		return stored, nil
	}
	available, reserved := internal.ReserveDeltas(stored.ReservedMicrocredits)
	entry, err := t.entry(stored, internal.EntryOrderReserve, stored.ReservedMicrocredits, now, cmd.ActorUserID, "")
	if err != nil {
		return api.Order{}, err
	}
	if _, applied, err := t.ledger.Apply(ctx, entry, available, reserved); err != nil {
		return api.Order{}, internal.StoreError(err)
	} else if !applied {
		return stored, nil
	}
	return stored, nil
}

// markRunning records the provider acceptance.
func (t *T) markRunning(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusRunning && current.ProviderReqID == cmd.ProviderReqID {
		return current, nil
	}
	if err := internal.RequireTransition(current.Status, internal.StatusRunning); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	updated := current
	updated.Status = internal.StatusRunning
	updated.ProviderReqID = cmd.ProviderReqID
	updated.StartedAt = now
	updated.UpdatedAt = now
	stored, err := t.orders.Update(ctx, updated, current.Status)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// markUncertain parks the order for human review.
func (t *T) markUncertain(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusUncertain {
		return current, nil
	}
	if err := internal.RequireTransition(current.Status, internal.StatusUncertain); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	updated := current
	updated.Status = internal.StatusUncertain
	updated.UncertainReason = cmd.Reason
	updated.UpdatedAt = now
	stored, err := t.orders.Update(ctx, updated, current.Status)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// settle consumes the actual charge and enforces the two ceilings.
func (t *T) settle(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusSettled {
		if current.ActualMicrocredits.Cmp(&cmd.Microcredits) != 0 {
			return api.Order{}, internal.Illegal("order: %s is already settled at %s", current.ID, current.ActualMicrocredits.String())
		}
		entry, err := t.entry(current, internal.EntryOrderSettle, current.ActualMicrocredits, t.now().UTC(), cmd.ActorUserID, "")
		if err != nil {
			return api.Order{}, err
		}
		available, reserved := internal.SettleDeltas(current.ActualMicrocredits)
		if _, applied, err := t.ledger.Apply(ctx, entry, available, reserved); err != nil {
			return api.Order{}, internal.StoreError(err)
		} else if !applied {
			return current, nil
		}
		return current, nil
	}
	if err := internal.RequireTransition(current.Status, internal.StatusSettled); err != nil {
		return api.Order{}, err
	}
	if err := internal.CheckSettle(current, cmd.Microcredits); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	updated := current
	updated.Status = internal.StatusSettled
	updated.ActualMicrocredits = cmd.Microcredits
	updated.SettledAt = now
	updated.UpdatedAt = now
	stored, err := t.orders.Update(ctx, updated, current.Status)
	if err != nil {
		// A concurrent settle may have won the transition; the ledger entry
		// below is idempotent, so report the stored row instead of failing.
		if errors.Is(err, api.ErrIllegalTransition) {
			if latest, loadErr := t.load(ctx, current.ID); loadErr == nil &&
				latest.Status == internal.StatusSettled &&
				latest.ActualMicrocredits.Cmp(&cmd.Microcredits) == 0 {
				return latest, nil
			}
		}
		return api.Order{}, internal.StoreError(err)
	}
	entry, err := t.entry(stored, internal.EntryOrderSettle, stored.ActualMicrocredits, now, cmd.ActorUserID, "")
	if err != nil {
		return api.Order{}, err
	}
	available, reserved := internal.SettleDeltas(stored.ActualMicrocredits)
	if _, applied, err := t.ledger.Apply(ctx, entry, available, reserved); err != nil {
		return api.Order{}, internal.StoreError(err)
	} else if !applied {
		return stored, nil
	}
	return stored, nil
}

// refund returns part of the held remainder to available.
func (t *T) refund(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if cmd.Microcredits.Sign() <= 0 {
		return api.Order{}, internal.Invalid("order: refund amount must be positive")
	}
	if err := internal.RequireTransition(current.Status, internal.StatusRefunded); err != nil {
		return api.Order{}, err
	}
	if err := internal.CheckRefund(current, cmd.Microcredits); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	entry, err := t.entry(current, internal.EntryOrderRefund, cmd.Microcredits, now, cmd.ActorUserID, "")
	if err != nil {
		return api.Order{}, err
	}
	entry.Memo = cmd.Reason
	available, reserved := internal.RefundDeltas(cmd.Microcredits)
	if _, applied, err := t.ledger.Apply(ctx, entry, available, reserved); err != nil {
		return api.Order{}, internal.StoreError(err)
	} else if !applied {
		// The one refund entry of this order already exists: report the stored
		// order instead of moving the balance a second time.
		return t.load(ctx, current.ID)
	}
	updated := current
	updated.Status = internal.StatusRefunded
	updated.RefundedAt = now
	updated.UpdatedAt = now
	updated.RefundedMicrocredits.Add(&current.RefundedMicrocredits, &cmd.Microcredits)
	stored, err := t.orders.Update(ctx, updated, current.Status)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// load fetches one order and classifies a missing row.
func (t *T) load(ctx context.Context, orderID string) (api.Order, error) {
	if orderID == "" {
		return api.Order{}, internal.Invalid("order: order_id is required")
	}
	order, err := t.orders.Get(ctx, orderID)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if order.ID == "" {
		return api.Order{}, internal.NotFound("order: %s does not exist", orderID)
	}
	return order, nil
}

// entry builds the ledger row for one order movement.
func (t *T) entry(order api.Order, entryType string, amount big.Int, now time.Time, actorUserID, referenceKey string) (api.LedgerEntry, error) {
	id, err := t.newID()
	if err != nil {
		return api.LedgerEntry{}, err
	}
	if referenceKey == "" {
		referenceKey = internal.Reference(order.ID, entryType)
	}
	entry := api.LedgerEntry{
		ID:           id,
		UserID:       order.UserID,
		EntryType:    entryType,
		ReferenceKey: referenceKey,
		OrderID:      order.ID,
		ActorUserID:  actorUserID,
		CreatedAt:    now,
	}
	entry.AmountMicrocredits = amount
	return entry, nil
}
