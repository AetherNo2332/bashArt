// axis: billing.order | root: Command

// Package order enforces the billing order state machine
// (reserved | running | settled | refunded | uncertain) and the two operations
// clocks. An illegal transition is an error; the money movement that belongs to
// a transition is committed through the Orders port's CommitNew (reserve) or
// CommitTransition (settle / refund / restore) in one store transaction
// together with the order row. The order package holds no ledger write port.
package order

import (
	"context"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/order/internal"
	"bashart/backend/foundation/tx"
)

// BillingReviewStaleAfter is the default operations patrol clock: an order that
// has not moved for 15 minutes shows up in the patrol report.
const BillingReviewStaleAfter = 15 * time.Minute

// AutoRefundRunningCutoff is the default automatic refund clock: an order must
// be at least 40 minutes old before the refund scan may touch it.
const AutoRefundRunningCutoff = 40 * time.Minute

// orders is the order's own narrow persistence port (see api.Orders for the
// assembled implementation). CommitNew and CommitTransition are the only write
// paths that move money: they write the order row and its ledger entries in
// one store transaction, so the facade never applies a ledger entry on its own
// and never leaves a half-account behind.
type orders interface {
	Get(ctx context.Context, orderID string) (api.Order, error)
	Update(ctx context.Context, order api.Order, expectedStatus string) (api.Order, error)
	CommitNew(ctx context.Context, order api.Order, entries []api.LedgerEntry) (api.Order, bool, error)
	CommitNewThen(ctx context.Context, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, bool, error)
	CommitTransition(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry) (api.Order, error)
	CommitTransitionThen(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error)
}

// ledger is the read-only balance seam used for the pre-write availability
// checks. The order package never writes the ledger itself: every movement is
// handed to the Orders port's atomic commit alongside the order row.
type ledger interface {
	Account(ctx context.Context, userID string) (api.Account, error)
}

// inspector is the read-only seam used by the patrol.
type inspector interface {
	Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error)
}

// costSource is the injected channel / catalog cost price seam (G3: the order
// package declares its own structurally identical local interface instead of
// importing api/deps.go).
type costSource interface {
	CostSnapshot(ctx context.Context, req api.CostSnapshotRequest) (api.CostSnapshot, error)
}

// Deps is the order's own dependency statement.
type Deps struct {
	Orders     orders
	Ledger     ledger
	Inspector  inspector
	CostSource costSource
	Now        func() time.Time
	NewID      func() (string, error)
	Thresholds func(capability string) api.Thresholds
}

// T is the order facade.
type T struct {
	orders     orders
	ledger     ledger
	inspector  inspector
	costSource costSource
	now        func() time.Time
	newID      func() (string, error)
	thresholds func(capability string) api.Thresholds
}

// Command is the single transition entry of the state machine. Kind is
// "reserve", "running", "settle", "refund", "restore" or "uncertain".
type Command struct {
	Kind string
	// OrderID identifies the order for every non-reserve kind. For a reserve it
	// is the pre-generated draft id when non-empty (an audited administrator
	// reserve mints it before the write so its audit target names the stored
	// order); an empty OrderID still makes reserve mint its own id.
	OrderID    string
	UserID     string
	Capability string
	// ModelKey/LogicalModelID/ChannelID/ChannelModelID are the frozen model/route
	// facts persisted on the order (key/id only, no display name).
	ModelKey       string
	LogicalModelID string
	ChannelID      string
	ChannelModelID string
	// Quantity is the persisted billable usage count (image count for fixed
	// image); 0 means unknown and is not defaulted to 1.
	Quantity int64
	// Resolution and VideoSeconds are request-side selector facts carried to the
	// cost source for tier matching only; they are not persisted on the order.
	Resolution   string
	VideoSeconds int64
	// IdempotencyKey is the reserve key for Kind "reserve", the caller's
	// whole-refund key for Kind "refund", and the recovery reference key for
	// Kind "restore-charge" / "waive".
	IdempotencyKey                   string
	Microcredits                     int64
	ChargeLimitSet                   bool
	ChargeLimitMicrocredits          int64
	MultiplierBPS                    int64
	BillingMode                      string
	PriceTierID                      string
	PriceTierVersion                 int64
	UserGroup                        string
	PriceCurrency                    string
	CurrencyRateMicrocredits         int64
	VideoFormulaTokens               int64
	ReferenceVideoDurationMillis     int64
	ReferenceVideoPixels             int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
	UnitPriceMicrocredits            int64
	// Usage carried by a usage-based settle.
	InputTokens          int64
	OutputTokens         int64
	CachedTokens         int64
	CacheWriteTokens     int64
	ActualDurationMillis int64
	// ActualQuantity is the settled actual delivered billable quantity (image
	// count for fixed image); 0 leaves the order's stored ActualQuantity
	// unchanged. It only corrects the fixed image cost quantity.
	ActualQuantity int64
	// HasDeclaredActual marks the operator-declared AdminResolve settle path:
	// the amount in DeclaredActual is used instead of computing from usage.
	HasDeclaredActual bool
	DeclaredActual    int64
	ProviderReqID     string
	ActorUserID       string
	Reason            string
	// Then is the governance callback the Module attaches to an audited admin
	// transition. It runs inside the same store transaction as the order write
	// and its ledger rows; nil for ordinary writes.
	Then func(tx.Tx) error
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
		costSource: deps.CostSource,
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
	case internal.KindRestore:
		return t.restore(ctx, cmd)
	case internal.KindRestoreCharge:
		return t.restoreCharge(ctx, cmd)
	case internal.KindWaive:
		return t.waive(ctx, cmd)
	case internal.KindUncertain:
		return t.markUncertain(ctx, cmd)
	default:
		return api.Order{}, internal.Invalid("order: unknown command kind %q", cmd.Kind)
	}
}

// Refund releases the whole held remainder to available. It is the single
// refund application in the capability: the refund scan reaches it through the
// same method, so the whole-refund rule and the idempotency key have exactly
// one enforcement point. idempotencyKey is required: the ledger reference is
// "order:<id>:refund:<key>" and the key is stored on the order, so replaying
// the same key and amount returns the refunded order without moving money
// again.
func (t *T) Refund(ctx context.Context, orderID string, amountMicrocredits int64, actorUserID, reason, idempotencyKey string) (api.Order, error) {
	return t.refund(ctx, Command{
		Kind:           internal.KindRefund,
		OrderID:        orderID,
		Microcredits:   amountMicrocredits,
		ActorUserID:    actorUserID,
		Reason:         reason,
		IdempotencyKey: idempotencyKey,
	})
}

// PrepareRetry re-arms a reserved or running order in place for a task retry
// without creating a second hold or ledger movement. It reuses
// CommitTransitionThen with no ledger entries so the conditional
// WHERE id = ? AND status = ? update holds the row lock inside s.db.Atomic
// while req.Then runs (rolling back updated_at and all callback writes if
// req.Then returns an error).
//
// Settled, uncertain and refunded orders are refused with ErrRetryNotAllowed.
// A concurrent reserved -> running transition is retried once; a concurrent
// move to settled, uncertain or refunded returns ErrRetryNotAllowed.
//
// Because billing_orders has no retry-log table and PrepareRetry moves no
// ledger entry, req.IdempotencyKey is validated non-empty here while durable
// deduplication belongs to the caller's transactional req.Then callback.
func (t *T) PrepareRetry(ctx context.Context, req api.PrepareRetryRequest) (api.Order, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return api.Order{}, internal.Invalid("order: prepare retry idempotency_key is required")
	}
	now := req.Now.UTC()
	if req.Now.IsZero() {
		now = t.now().UTC()
	}
	for attempt := 0; attempt < 2; attempt++ {
		current, err := t.load(ctx, req.OrderID)
		if err != nil {
			return api.Order{}, err
		}
		if !internal.CanPrepareRetry(current.Status) {
			return api.Order{}, internal.RetryNotAllowed("order: retry of %s is only allowed from reserved or running, not %s", current.ID, current.Status)
		}
		updated := current
		updated.UpdatedAt = now
		stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, nil, req.Then)
		if err == nil {
			return stored, nil
		}
		if errors.Is(err, api.ErrIllegalTransition) {
			latest, loadErr := t.load(ctx, current.ID)
			if loadErr != nil {
				return api.Order{}, loadErr
			}
			if !internal.CanPrepareRetry(latest.Status) {
				return api.Order{}, internal.RetryNotAllowed("order: retry of %s is only allowed from reserved or running, not %s", latest.ID, latest.Status)
			}
			continue
		}
		return api.Order{}, internal.StoreError(err)
	}
	return api.Order{}, internal.Illegal("order: prepare retry for %s conflicted with concurrent status updates", strings.TrimSpace(req.OrderID))
}

// ReviewStale reports every in-flight order that crossed its capability's
// patrol clock. It is an alarm, not a refund filter.
func (t *T) ReviewStale(ctx context.Context, now time.Time) (ReviewStats, error) {
	rows, err := t.inspector.Scan(ctx, internal.InFlightStatuses(), now, internal.MaxScan)
	if err != nil {
		return ReviewStats{}, internal.StoreError(err)
	}
	stats := ReviewStats{Stale: make([]api.Order, 0, len(rows))}
	// Resolve one capability's clocks once per patrol: the assembly resolver
	// reads the live policysettings switch, and a scan of many orders must not
	// turn into one policy read per row.
	resolved := map[string]api.Thresholds{}
	for _, row := range rows {
		thresholds, ok := resolved[row.Capability]
		if !ok {
			thresholds = internal.Thresholds(t.thresholds, row.Capability)
			resolved[row.Capability] = thresholds
		}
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
	mode, err := internal.NormalizeBillingMode(cmd.BillingMode)
	if err != nil {
		return api.Order{}, err
	}
	bps, err := internal.NormalizeMultiplier(cmd.MultiplierBPS)
	if err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	account, err := t.ledger.Account(ctx, cmd.UserID)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if account.AvailableMicrocredits < cmd.Microcredits {
		return api.Order{}, internal.Insufficient("order: available %d is below the requested %d",
			account.AvailableMicrocredits, cmd.Microcredits)
	}
	id := strings.TrimSpace(cmd.OrderID)
	if id == "" {
		id, err = t.newID()
		if err != nil {
			return api.Order{}, err
		}
	}
	draft := api.Order{
		ID:                           id,
		UserID:                       cmd.UserID,
		Capability:                   cmd.Capability,
		ModelKey:                     cmd.ModelKey,
		LogicalModelID:               cmd.LogicalModelID,
		ChannelID:                    cmd.ChannelID,
		ChannelModelID:               cmd.ChannelModelID,
		Quantity:                     cmd.Quantity,
		Status:                       internal.StatusReserved,
		BillingMode:                  mode,
		UsageAvailable:               true,
		ChargeLimitSet:               cmd.ChargeLimitSet,
		MultiplierBPS:                bps,
		IdempotencyKey:               cmd.IdempotencyKey,
		PriceTierID:                  cmd.PriceTierID,
		PriceTierVersion:             cmd.PriceTierVersion,
		UserGroup:                    orDefault(cmd.UserGroup, "default"),
		PriceCurrency:                orDefault(cmd.PriceCurrency, "CNY"),
		VideoFormulaTokens:           cmd.VideoFormulaTokens,
		ReferenceVideoDurationMillis: cmd.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:         cmd.ReferenceVideoPixels,
		CreatedAt:                    now,
		UpdatedAt:                    now,
	}
	draft.ReservedMicrocredits = cmd.Microcredits
	draft.ChargeLimitMicrocredits = cmd.ChargeLimitMicrocredits
	draft.CurrencyRateMicrocredits = cmd.CurrencyRateMicrocredits
	draft.InputTokenPriceMicrocredits = cmd.InputTokenPriceMicrocredits
	draft.OutputTokenPriceMicrocredits = cmd.OutputTokenPriceMicrocredits
	draft.CachedTokenPriceMicrocredits = cmd.CachedTokenPriceMicrocredits
	draft.CacheWriteTokenPriceMicrocredits = cmd.CacheWriteTokenPriceMicrocredits
	draft.UnitPriceMicrocredits = cmd.UnitPriceMicrocredits
	// Reject a negative price snapshot before the hold is written: otherwise the
	// order would be reserved and could never settle (PlanSettle would refuse it).
	if err := internal.ValidateSnapshot(draft); err != nil {
		return api.Order{}, err
	}
	// Freeze the upstream cost snapshot at reserve. A nil cost source leaves
	// every cost line unknown (nil); a source failure is classified as a store
	// / service unavailable and aborts the reserve instead of writing an
	// unknown cost. The cost fields are carried by later transitions unchanged.
	if t.costSource != nil {
		cost, err := t.costSource.CostSnapshot(ctx, api.CostSnapshotRequest{
			Capability:       cmd.Capability,
			BillingMode:      mode,
			PriceTierID:      cmd.PriceTierID,
			PriceTierVersion: cmd.PriceTierVersion,
			UserGroup:        cmd.UserGroup,
			MultiplierBPS:    bps,
			ModelKey:         cmd.ModelKey,
			LogicalModelID:   cmd.LogicalModelID,
			ChannelID:        cmd.ChannelID,
			ChannelModelID:   cmd.ChannelModelID,
			Resolution:       cmd.Resolution,
			VideoSeconds:     cmd.VideoSeconds,
		})
		if err != nil {
			return api.Order{}, internal.StoreError(err)
		}
		if err := applyCostSnapshot(&draft, cost); err != nil {
			return api.Order{}, err
		}
	}
	entry, err := t.entry(draft, internal.EntryOrderReserve, draft.ReservedMicrocredits, now, cmd.ActorUserID, "")
	if err != nil {
		return api.Order{}, err
	}
	entry.AvailableDeltaMicrocredits, entry.ReservedDeltaMicrocredits = internal.ReserveDeltas(draft.ReservedMicrocredits)
	// One store transaction inserts the order and places the hold. A replay of
	// the same (user, idempotency_key) returns the stored order and applies no
	// ledger entry; any failure rolls both writes back.
	stored, _, err := t.orders.CommitNewThen(ctx, draft, []api.LedgerEntry{entry}, cmd.Then)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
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
	stored, err := t.statusTransition(ctx, current, updated, cmd.Then)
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
	stored, err := t.statusTransition(ctx, current, updated, cmd.Then)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// settle charges measured usage (or an operator-declared amount from
// AdminResolve) against the order's price snapshot. The order_settle ledger row
// releases min(A, R) of the hold and charges any supplement from available; a
// following order_refund row (reference "order:<id>:settle-refund") returns
// max(R-A, 0) and the order stays settled.
func (t *T) settle(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	var plan internal.SettleMovement
	if cmd.HasDeclaredActual {
		plan, err = internal.PlanDeclaredSettle(current, cmd.DeclaredActual)
	} else {
		plan, err = internal.PlanSettle(current, api.SettleRequest{
			OrderID:              cmd.OrderID,
			InputTokens:          cmd.InputTokens,
			OutputTokens:         cmd.OutputTokens,
			CachedTokens:         cmd.CachedTokens,
			CacheWriteTokens:     cmd.CacheWriteTokens,
			ActualDurationMillis: cmd.ActualDurationMillis,
			Quantity:             cmd.ActualQuantity,
		})
	}
	if err != nil {
		return api.Order{}, err
	}

	if current.Status == internal.StatusSettled {
		// Same-value replay: a settled order accepts only the same actual.
		if current.ActualMicrocredits != plan.Actual {
			return api.Order{}, internal.Illegal("order: %s is already settled at %d; refusing a different actual %d",
				current.ID, current.ActualMicrocredits, plan.Actual)
		}
		return current, nil
	}
	if err := internal.RequireTransition(current.Status, internal.StatusSettled); err != nil {
		return api.Order{}, err
	}

	// A supplement is an available-balance charge: fail before writing any state
	// when available cannot cover it, so the account can never go negative.
	if plan.Supplement > 0 {
		account, err := t.ledger.Account(ctx, current.UserID)
		if err != nil {
			return api.Order{}, internal.StoreError(err)
		}
		if account.AvailableMicrocredits < plan.Supplement {
			return api.Order{}, internal.Insufficient("order: available %d is below the supplement %d of %s",
				account.AvailableMicrocredits, plan.Supplement, current.ID)
		}
	}

	now := t.now().UTC()
	updated := current
	updated.Status = internal.StatusSettled
	updated.ActualMicrocredits = plan.Actual
	updated.SettledAt = now
	updated.UpdatedAt = now
	updated.RefundedMicrocredits, err = internal.AddChecked(current.RefundedMicrocredits, plan.Refund)
	if err != nil {
		return api.Order{}, err
	}
	// A positive reported actual quantity corrects the fixed image cost fact;
	// 0 leaves the stored ActualQuantity (and the reserve-frozen Quantity)
	// untouched.
	if cmd.ActualQuantity > 0 {
		updated.ActualQuantity = cmd.ActualQuantity
	}
	if cmd.HasDeclaredActual {
		// An operator-declared amount is not backed by measured usage: mark the
		// usage snapshot untrusted so no reader mistakes the zero usage columns
		// for a real zero-usage settlement. Normal usage settlements keep the
		// reserve-era value (true for new orders).
		updated.UsageAvailable = false
	} else {
		updated.InputTokens = cmd.InputTokens
		updated.OutputTokens = cmd.OutputTokens
		updated.CachedTokens = cmd.CachedTokens
		updated.CacheWriteTokens = cmd.CacheWriteTokens
		updated.ActualDurationMillis = cmd.ActualDurationMillis
	}
	entry, err := t.entry(updated, internal.EntryOrderSettle, plan.Actual, now, cmd.ActorUserID, "")
	if err != nil {
		return api.Order{}, err
	}
	entry.AvailableDeltaMicrocredits = plan.AvailableDelta
	entry.ReservedDeltaMicrocredits = plan.ReservedDelta
	entries := []api.LedgerEntry{entry}
	if plan.Refund > 0 {
		refundEntry, err := t.entry(updated, internal.EntryOrderRefund, plan.Refund, now, cmd.ActorUserID, internal.SettleRefundReference(updated.ID))
		if err != nil {
			return api.Order{}, err
		}
		refundEntry.Memo = "settle difference refund"
		refundEntry.AvailableDeltaMicrocredits, refundEntry.ReservedDeltaMicrocredits = internal.RefundDeltas(plan.Refund)
		entries = append(entries, refundEntry)
	}
	// The order UPDATE and every ledger row (settle, plus the settle-refund
	// difference) commit or roll back together in one store transaction.
	stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, entries, cmd.Then)
	if err != nil {
		// A concurrent settle may have won the conditional update before this
		// transaction applied anything. Report the stored row when the winner
		// settled at the same actual; a different actual is the same illegal
		// replay a sequential caller would get.
		if errors.Is(err, api.ErrIllegalTransition) {
			if latest, loadErr := t.load(ctx, current.ID); loadErr == nil {
				switch latest.Status {
				case internal.StatusSettled:
					if latest.ActualMicrocredits == plan.Actual {
						return latest, nil
					}
					return api.Order{}, internal.Illegal("order: %s is already settled at %d; refusing a different actual %d",
						latest.ID, latest.ActualMicrocredits, plan.Actual)
				case internal.StatusRefunded:
					return api.Order{}, internal.Illegal("order: %s is already refunded; refusing to settle it", current.ID)
				}
			}
		}
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// refund returns the whole held remainder to available. The order must be
// in-flight; settled is terminal and refunded only replays the same key and
// amount. The ledger row is keyed "order:<id>:refund:<key>" and is written in
// the same transaction as the conditional order update: only one concurrent
// caller can move the order out of its in-flight status, so two different keys
// can never both release the hold. A losing caller re-reads the stored order
// and reports either the matching replay or the same refusal a sequential
// caller would get.
func (t *T) refund(ctx context.Context, cmd Command) (api.Order, error) {
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	key := strings.TrimSpace(cmd.IdempotencyKey)
	if key == "" {
		return api.Order{}, internal.Invalid("order: refund idempotency_key is required")
	}
	if cmd.Microcredits <= 0 {
		return api.Order{}, internal.Invalid("order: refund amount must be positive")
	}
	if current.Status == internal.StatusRefunded {
		// Same key + same amount is the idempotent replay of the refund that
		// already happened. A different amount under the same key conflicts; a
		// different key is an ordinary transition out of the terminal refunded
		// state and is refused. The fingerprint persisted on the order is the
		// key and the refunded amount; actor and reason stay audit metadata.
		if current.RefundIdempotencyKey == key {
			if current.RefundedMicrocredits == cmd.Microcredits {
				return current, nil
			}
			return api.Order{}, internal.Invalid("order: refund idempotency key %q was already used with a different amount for %s",
				key, current.ID)
		}
		return api.Order{}, internal.Illegal("order: %s is already refunded under a different idempotency key", current.ID)
	}
	if err := internal.RequireTransition(current.Status, internal.StatusRefunded); err != nil {
		return api.Order{}, err
	}
	if err := internal.CheckRefund(current, cmd.Microcredits); err != nil {
		return api.Order{}, err
	}
	now := t.now().UTC()
	entry, err := t.entry(current, internal.EntryOrderRefund, cmd.Microcredits, now, cmd.ActorUserID, internal.RefundReference(current.ID, key))
	if err != nil {
		return api.Order{}, err
	}
	entry.Memo = cmd.Reason
	entry.AvailableDeltaMicrocredits, entry.ReservedDeltaMicrocredits = internal.RefundDeltas(cmd.Microcredits)
	updated := current
	updated.Status = internal.StatusRefunded
	updated.RefundedAt = now
	updated.UpdatedAt = now
	updated.RefundedMicrocredits, err = internal.AddChecked(current.RefundedMicrocredits, cmd.Microcredits)
	if err != nil {
		return api.Order{}, err
	}
	updated.RefundIdempotencyKey = key
	// The conditional UPDATE (status must still be the one we loaded) and the
	// order_refund row commit or roll back together. Two concurrent callers
	// both load an in-flight order, but only one can win the UPDATE; the loser
	// applies no ledger entry at all.
	stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, []api.LedgerEntry{entry}, cmd.Then)
	if err != nil {
		if errors.Is(err, api.ErrIllegalTransition) {
			// Another writer moved the order before our transaction. Re-read
			// the stored row and answer with the replay/refusal semantics of a
			// sequential call: a winner with the same key and amount is this
			// call's idempotent result, anything else is refused.
			latest, loadErr := t.load(ctx, current.ID)
			if loadErr != nil {
				return api.Order{}, loadErr
			}
			if latest.Status == internal.StatusRefunded {
				if latest.RefundIdempotencyKey == key {
					if latest.RefundedMicrocredits == cmd.Microcredits {
						return latest, nil
					}
					return api.Order{}, internal.Invalid("order: refund idempotency key %q was already used with a different amount for %s",
						key, current.ID)
				}
				return api.Order{}, internal.Illegal("order: %s is already refunded under a different idempotency key", current.ID)
			}
			if latest.Status == internal.StatusSettled {
				return api.Order{}, internal.Illegal("order: %s is already settled; refusing to refund it", current.ID)
			}
			// The order is still in flight in another status (running or
			// uncertain): that transition is legal, so a retry can succeed.
		}
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// restore reverses a whole refund: it recomputes the actual from the usage in
// cmd, charges that actual directly from available (the hold was released by
// the refund) and moves the order from refunded to settled. It is the only
// outgoing edge of refunded. A settled order returns the current snapshot
// idempotently; any other state is an illegal transition. A non-empty
// administrator actor is enforced here as well as at the module boundary.
func (t *T) restore(ctx context.Context, cmd Command) (api.Order, error) {
	actor := strings.TrimSpace(cmd.ActorUserID)
	if actor == "" {
		return api.Order{}, internal.Invalid("order: restore requires a non-empty administrator actor")
	}
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusSettled {
		// A settled order is the idempotent replay of a successful restore. It
		// is returned as stored without re-reading usage or touching money.
		return current, nil
	}
	if !internal.CanRestore(current.Status) {
		return api.Order{}, internal.Illegal("order: restoring %s is only allowed from refunded, not %s", current.ID, current.Status)
	}
	plan, err := internal.PlanRestore(current, api.SettleRequest{
		OrderID:              cmd.OrderID,
		InputTokens:          cmd.InputTokens,
		OutputTokens:         cmd.OutputTokens,
		CachedTokens:         cmd.CachedTokens,
		CacheWriteTokens:     cmd.CacheWriteTokens,
		ActualDurationMillis: cmd.ActualDurationMillis,
	})
	if err != nil {
		return api.Order{}, err
	}
	actual := plan.Actual
	// The hold was already returned to available by the refund. Check the
	// available balance before writing anything so a restore can never make it
	// negative; the ledger enforces the same invariant inside its transaction.
	if actual > 0 {
		account, err := t.ledger.Account(ctx, current.UserID)
		if err != nil {
			return api.Order{}, internal.StoreError(err)
		}
		if account.AvailableMicrocredits < actual {
			return api.Order{}, internal.Insufficient("order: available %d is below the restore charge %d of %s",
				account.AvailableMicrocredits, actual, current.ID)
		}
	}
	now := t.now().UTC()
	entry, err := t.entry(current, internal.EntryOrderSettle, actual, now, actor, internal.RestoreReference(current.ID))
	if err != nil {
		return api.Order{}, err
	}
	entry.Memo = "restore refunded order"
	entry.AvailableDeltaMicrocredits = -actual
	entry.ReservedDeltaMicrocredits = 0
	updated := current
	updated.Status = internal.StatusSettled
	updated.ActualMicrocredits = actual
	updated.RefundedMicrocredits = plan.Refund
	updated.SettledAt = now
	updated.RefundedAt = time.Time{}
	updated.RefundIdempotencyKey = ""
	updated.UsageAvailable = true
	updated.InputTokens = cmd.InputTokens
	updated.OutputTokens = cmd.OutputTokens
	updated.CachedTokens = cmd.CachedTokens
	updated.CacheWriteTokens = cmd.CacheWriteTokens
	updated.ActualDurationMillis = cmd.ActualDurationMillis
	updated.UpdatedAt = now
	// The refunded -> settled conditional UPDATE and the restore row commit or
	// roll back together; a concurrent restore can win the UPDATE at most once
	// and the loser applies no ledger entry.
	stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, []api.LedgerEntry{entry}, cmd.Then)
	if err != nil {
		if errors.Is(err, api.ErrIllegalTransition) {
			if latest, loadErr := t.load(ctx, current.ID); loadErr == nil && latest.Status == internal.StatusSettled {
				return latest, nil
			}
		}
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// restoreCharge is the administrator recovery decision "charge the declared
// amount after a refund" (D-1). The refund already released the hold to
// available, so the declared amount is charged directly from available with
// one order_settle row; the refunded order moves to settled with Actual set to
// the declared amount and its refund fields cleared. The charge is operator-
// declared, so the usage snapshot is marked untrusted. A settled order is the
// idempotent replay handled before the gate; any other state is an illegal
// transition. A non-empty actor is enforced here as well as at the module
// boundary.
func (t *T) restoreCharge(ctx context.Context, cmd Command) (api.Order, error) {
	actor := strings.TrimSpace(cmd.ActorUserID)
	if actor == "" {
		return api.Order{}, internal.Invalid("order: restore-charge requires a non-empty administrator actor")
	}
	if cmd.Microcredits <= 0 {
		return api.Order{}, internal.Invalid("order: restore-charge amount must be positive")
	}
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusSettled {
		// A settled order is the idempotent replay of a successful restore-charge.
		return current, nil
	}
	if !internal.CanRestore(current.Status) {
		return api.Order{}, internal.Illegal("order: restoring %s is only allowed from refunded, not %s", current.ID, current.Status)
	}
	amount := cmd.Microcredits
	// The hold was already returned to available by the refund. Check the
	// available balance before writing anything so a restore-charge can never
	// make it negative; the ledger enforces the same invariant inside its
	// transaction.
	account, err := t.ledger.Account(ctx, current.UserID)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if account.AvailableMicrocredits < amount {
		return api.Order{}, internal.Insufficient("order: available %d is below the restore-charge %d of %s",
			account.AvailableMicrocredits, amount, current.ID)
	}
	now := t.now().UTC()
	entry, err := t.entry(current, internal.EntryOrderSettle, amount, now, actor, internal.RestoreChargeReference(current.ID, cmd.IdempotencyKey))
	if err != nil {
		return api.Order{}, err
	}
	entry.Memo = "admin restore-charge"
	entry.AvailableDeltaMicrocredits = -amount
	entry.ReservedDeltaMicrocredits = 0
	updated := current
	updated.Status = internal.StatusSettled
	updated.ActualMicrocredits = amount
	updated.SettledAt = now
	// Keep RefundedMicrocredits as the historical refund record (same as restore);
	// only the refund markers are cleared.
	updated.RefundedAt = time.Time{}
	updated.RefundIdempotencyKey = ""
	updated.UsageAvailable = false
	updated.UpdatedAt = now
	stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, []api.LedgerEntry{entry}, cmd.Then)
	if err != nil {
		if errors.Is(err, api.ErrIllegalTransition) {
			if latest, loadErr := t.load(ctx, current.ID); loadErr == nil && latest.Status == internal.StatusSettled {
				return latest, nil
			}
		}
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// waive is the administrator recovery decision "forgive the order" (D-1): the
// refund stands, no ledger movement is written, and the refunded order moves to
// the terminal waived status. A waived order is the idempotent replay handled
// before the gate; any other state is an illegal transition. A non-empty actor
// is enforced here as well as at the module boundary.
func (t *T) waive(ctx context.Context, cmd Command) (api.Order, error) {
	actor := strings.TrimSpace(cmd.ActorUserID)
	if actor == "" {
		return api.Order{}, internal.Invalid("order: waive requires a non-empty administrator actor")
	}
	current, err := t.load(ctx, cmd.OrderID)
	if err != nil {
		return api.Order{}, err
	}
	if current.Status == internal.StatusWaived {
		return current, nil
	}
	if !internal.CanWaive(current.Status) {
		return api.Order{}, internal.Illegal("order: waiving %s is only allowed from refunded, not %s", current.ID, current.Status)
	}
	now := t.now().UTC()
	updated := current
	updated.Status = internal.StatusWaived
	updated.UpdatedAt = now
	stored, err := t.orders.CommitTransitionThen(ctx, current.Status, updated, nil, cmd.Then)
	if err != nil {
		if errors.Is(err, api.ErrIllegalTransition) {
			if latest, loadErr := t.load(ctx, current.ID); loadErr == nil && latest.Status == internal.StatusWaived {
				return latest, nil
			}
		}
		return api.Order{}, internal.StoreError(err)
	}
	return stored, nil
}

// statusTransition writes a status-only order change (running or uncertain). A
// command without Then keeps the plain guarded Update. A command that carries a
// governance callback (the audited administrator write) goes through
// CommitTransitionThen with no ledger entries, so the guarded UPDATE and the
// audit append commit or roll back together in one store transaction.
func (t *T) statusTransition(ctx context.Context, current, updated api.Order, then func(tx.Tx) error) (api.Order, error) {
	if then == nil {
		return t.orders.Update(ctx, updated, current.Status)
	}
	return t.orders.CommitTransitionThen(ctx, current.Status, updated, nil, then)
}

// load fetches one order and classifies a missing row.
func (t *T) load(ctx context.Context, orderID string) (api.Order, error) {
	id := strings.TrimSpace(orderID)
	if id == "" {
		return api.Order{}, internal.Invalid("order: order_id is required")
	}
	order, err := t.orders.Get(ctx, id)
	if err != nil {
		return api.Order{}, internal.StoreError(err)
	}
	if order.ID == "" {
		return api.Order{}, internal.NotFound("order: %s does not exist", id)
	}
	return order, nil
}

// entry builds the ledger row for one order movement.
func (t *T) entry(order api.Order, entryType string, amount int64, now time.Time, actorUserID, referenceKey string) (api.LedgerEntry, error) {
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

// applyCostSnapshot maps the injected cost answer onto the draft's frozen
// cost snapshot. A nil amount stays nil (unknown, never a free zero cost); a
// non-nil negative cost is an invalid snapshot rather than a silent zero.
func applyCostSnapshot(draft *api.Order, cost api.CostSnapshot) error {
	pairs := []struct {
		target **int64
		value  *int64
	}{
		{&draft.CostInputTokenPriceMicrocredits, cost.InputTokenPriceMicrocredits},
		{&draft.CostOutputTokenPriceMicrocredits, cost.OutputTokenPriceMicrocredits},
		{&draft.CostCachedTokenPriceMicrocredits, cost.CachedTokenPriceMicrocredits},
		{&draft.CostCacheWriteTokenPriceMicrocredits, cost.CacheWriteTokenPriceMicrocredits},
		{&draft.CostUnitPriceMicrocredits, cost.UnitPriceMicrocredits},
	}
	for _, pair := range pairs {
		if pair.value != nil && *pair.value < 0 {
			return internal.Invalid("order: cost snapshot contains a negative value")
		}
		*pair.target = pair.value
	}
	draft.CostCurrency = strings.TrimSpace(cost.Currency)
	draft.CostCurrencyRateMicrocredits = cost.CurrencyRateMicrocredits
	return nil
}

// orDefault keeps the schema defaults of the snapshot columns when a caller
// leaves an optional string empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
