package billing

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/billing/admin"
	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/order"
	"bashart/backend/capability/billing/policy"
	"bashart/backend/capability/billing/pricing"
	"bashart/backend/capability/billing/records"
	"bashart/backend/capability/billing/refund"
	"bashart/backend/capability/billing/wallet"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/tx"
)

// Module is the billing aggregate. It holds one immutable facade per invariant
// subpackage and implements api.Quoter, api.OrderManager, api.Wallet and
// api.CommissionCreditor by forwarding, so a use case never reaches a
// subpackage directly. Top-up checkout/reconciliation belong to
// capability/payment and affiliate binding/commission belong to
// capability/affiliate.
type Module struct {
	pricing *pricing.T
	policy  *policy.T
	wallet  *wallet.T
	orders  *order.T
	// orderStore is the order read seam (api.Orders.Get / ListOrders): the read
	// model Order must not go through the order facade, whose exported method
	// budget is reserved for the transitions (G1). It is the same store the
	// order facade writes through.
	orderStore api.Orders
	// shop is the redeem-code seam retained for the administrator disable axis.
	shop     api.Shop
	refunds  *refund.T
	records  *records.T
	accounts *admin.T
	ledger   api.Ledger
	audit    auditmodel.Sink
	now      func() time.Time
	newID    func() (string, error)
}

// The administrator read contracts are implemented by forwarding to records
// and to the dedicated admin account-snapshot subpackage.
var (
	_ api.BillingAdminRead           = (*Module)(nil)
	_ api.AdminAccountsReader        = (*Module)(nil)
	_ api.CreditPolicyManager        = (*Module)(nil)
	_ api.AdminOrderMetricsReader    = (*Module)(nil)
	_ api.BillingAdminOverviewReader = (*Module)(nil)
	_ api.RecoveryDecision           = (*Module)(nil)
	_ api.BonusCreditor              = (*Module)(nil)
)

// New is the only constructor of the billing capability.
func New(deps api.Deps) (*Module, error) {
	if err := validate(deps); err != nil {
		return nil, err
	}
	pricingT, err := pricing.New(pricing.Deps{})
	if err != nil {
		return nil, err
	}
	policyT, err := policy.New(policy.Deps{Store: deps.CreditPolicy})
	if err != nil {
		return nil, err
	}
	walletT, err := wallet.New(wallet.Deps{
		Ledger: deps.Ledger,
		Shop:   deps.Shop,
		Now:    deps.Now,
		NewID:  deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	orderT, err := order.New(order.Deps{
		Orders:     deps.Orders,
		Ledger:     deps.Ledger,
		Inspector:  deps.Patrol,
		CostSource: deps.CostSource,
		Now:        deps.Now,
		NewID:      deps.NewID,
		Thresholds: deps.Thresholds,
	})
	if err != nil {
		return nil, err
	}
	refundT, err := refund.New(refund.Deps{
		Orders:     deps.Orders,
		Inspector:  deps.Patrol,
		Refunds:    orderT,
		Backoff:    deps.Backoff,
		Facts:      deps.Facts,
		Now:        deps.Now,
		Thresholds: deps.Thresholds,
	})
	if err != nil {
		return nil, err
	}
	recordsT, err := records.New(records.Deps{
		Ledger:        deps.Ledger,
		Shop:          deps.Shop,
		Orders:        deps.Orders,
		ModelNames:    deps.ModelNames,
		ResolveFilter: wallet.ResolveEntryFilter,
	})
	if err != nil {
		return nil, err
	}
	accountsT, err := admin.New(admin.Deps{Ledger: deps.Ledger})
	if err != nil {
		return nil, err
	}
	return &Module{
		pricing:    pricingT,
		policy:     policyT,
		wallet:     walletT,
		orders:     orderT,
		orderStore: deps.Orders,
		shop:       deps.Shop,
		refunds:    refundT,
		records:    recordsT,
		accounts:   accountsT,
		ledger:     deps.Ledger,
		audit:      deps.Audit,
		now:        deps.Now,
		newID:      deps.NewID,
	}, nil
}

// validate rejects an incomplete dependency statement before anything is built.
func validate(deps api.Deps) error {
	switch {
	case deps.Ledger == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Ledger is required")
	case deps.Orders == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Orders is required")
	case deps.Patrol == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Patrol is required")
	case deps.Backoff == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Backoff is required")
	case deps.Shop == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Shop is required")
	case deps.Now == nil || deps.NewID == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Now and api.Deps.NewID are required")
	case deps.Facts == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Facts is required")
	case deps.Audit == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Audit is required")
	}
	return nil
}

// adminActor trims and validates the administrator actor of an audited order
// write. The surface resolves the live administrator; a blank actor is refused
// before any write so an audit entry can never be anonymous or fabricated.
func adminActor(actorUserID, action string) (string, error) {
	actor := strings.TrimSpace(actorUserID)
	if actor == "" {
		return "", fmt.Errorf("%w: %s requires a non-empty administrator actor", api.ErrInvalidRequest, action)
	}
	return actor, nil
}

// auditThen builds the governance callback that appends entry inside the store
// transaction of the write that actually happened. The order facade hands it to
// the store's CommitNewThen / CommitTransitionThen, which run it last; an append
// failure rolls the order write and every ledger row back, and a refused or
// replayed write never reaches it.
func (m *Module) auditThen(ctx context.Context, entry auditmodel.Entry) func(tx.Tx) error {
	return func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
}

// Quote is the repository-wide pricing entry point; there is no other. The
// pricing facade owns capability normalization, the billing-mode default and
// dispatch across the token, fixed and per_second formulas.
func (m *Module) Quote(ctx context.Context, req api.QuoteRequest) (api.BillingQuote, error) {
	return m.pricing.Quote(req)
}

// reserveCommand projects a ReserveRequest onto the order facade command. Both
// Reserve and AdminReserve use it so they carry the same frozen price snapshot;
// only the audited administrator entry adds a pre-generated order id, the
// actor and a governance callback. ReserveRequest.Then is preserved.
func reserveCommand(req api.ReserveRequest) order.Command {
	cmd := order.Command{
		Kind:                         "reserve",
		OrderID:                      req.OrderID,
		UserID:                       req.UserID,
		Capability:                   req.Capability,
		ModelKey:                     req.ModelKey,
		LogicalModelID:               req.LogicalModelID,
		ChannelID:                    req.ChannelID,
		ChannelModelID:               req.ChannelModelID,
		Quantity:                     req.Quantity,
		Resolution:                   req.Resolution,
		VideoSeconds:                 req.VideoSeconds,
		IdempotencyKey:               req.IdempotencyKey,
		Microcredits:                 req.Microcredits,
		ChargeLimitSet:               req.ChargeLimitSet,
		MultiplierBPS:                req.MultiplierBPS,
		BillingMode:                  req.BillingMode,
		PriceTierID:                  req.PriceTierID,
		PriceTierVersion:             req.PriceTierVersion,
		UserGroup:                    req.UserGroup,
		PriceCurrency:                req.PriceCurrency,
		CurrencyRateMicrocredits:     req.CurrencyRateMicrocredits,
		VideoFormulaTokens:           req.VideoFormulaTokens,
		ReferenceVideoDurationMillis: req.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:         req.ReferenceVideoPixels,
	}
	cmd.ChargeLimitMicrocredits = req.ChargeLimitMicrocredits
	cmd.InputTokenPriceMicrocredits = req.InputTokenPriceMicrocredits
	cmd.OutputTokenPriceMicrocredits = req.OutputTokenPriceMicrocredits
	cmd.CachedTokenPriceMicrocredits = req.CachedTokenPriceMicrocredits
	cmd.CacheWriteTokenPriceMicrocredits = req.CacheWriteTokenPriceMicrocredits
	cmd.UnitPriceMicrocredits = req.UnitPriceMicrocredits
	cmd.Then = req.Then
	return cmd
}

// Reserve places a hold and records order_reserve. It is the trusted
// in-process entry and writes no audit entry; AdminReserve is the audited
// administrator entry.
func (m *Module) Reserve(ctx context.Context, req api.ReserveRequest) (api.Order, error) {
	return m.orders.Apply(ctx, reserveCommand(req))
}

// AdminReserve is the audited administrator reserve. It mints the order id
// before the write so the audit target names the stored order, and composes
// the caller's ReserveRequest.Then (the S2 seam) with the governance append:
// the caller's Then runs first inside the same reserve transaction and the
// audit append follows it. A failure from either callback rolls the order, its
// hold and both callbacks' writes back together; a replay of the same
// (UserID, IdempotencyKey) runs neither callback and writes no audit entry.
func (m *Module) AdminReserve(ctx context.Context, actorUserID string, req api.ReserveRequest) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin reserve")
	if err != nil {
		return api.Order{}, err
	}
	orderID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	mode := strings.TrimSpace(req.BillingMode)
	if mode == "" {
		mode = "token"
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_reserve",
		TargetType:  "billing_order",
		TargetID:    orderID,
		Summary:     fmt.Sprintf("admin reserve order %s for user %s amount=%d", orderID, req.UserID, req.Microcredits),
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            orderID,
			"user_id":             req.UserID,
			"amount_microcredits": strconv.FormatInt(req.Microcredits, 10),
			"billing_mode":        mode,
			"capability":          req.Capability,
		},
	}
	cmd := reserveCommand(req)
	cmd.OrderID = orderID
	cmd.ActorUserID = actor
	callerThen := req.Then
	cmd.Then = func(txn tx.Tx) error {
		// The caller's reserve callback (the S2 task/binding seam) runs first;
		// the audit append follows it in the same transaction. Either error
		// aborts the reserve and rolls both back; CommitNewThen skips both on
		// a replay.
		if callerThen != nil {
			if err := callerThen(txn); err != nil {
				return err
			}
		}
		return m.audit.AppendTx(ctx, txn, entry)
	}
	return m.orders.Apply(ctx, cmd)
}

// MarkRunning records the provider acceptance. It is the trusted in-process
// entry and writes no audit entry; AdminMarkRunning is the audited
// administrator entry.
func (m *Module) MarkRunning(ctx context.Context, orderID, providerReqID string) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{Kind: "running", OrderID: orderID, ProviderReqID: providerReqID})
}

// AdminMarkRunning is the audited administrator variant of MarkRunning. The
// guarded status update and the billing.admin_running append share one store
// transaction; a same-state replay is a no-op and records no audit entry.
func (m *Module) AdminMarkRunning(ctx context.Context, actorUserID, orderID, providerReqID string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin running")
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(orderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_running",
		TargetType:  "billing_order",
		TargetID:    targetID,
		Summary:     fmt.Sprintf("admin mark order %s running provider_req_id=%s", targetID, providerReqID),
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":        targetID,
			"provider_req_id": providerReqID,
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:          "running",
		OrderID:       orderID,
		ProviderReqID: providerReqID,
		Then:          m.auditThen(ctx, entry),
	})
}

// Order reads one order snapshot by id straight from the order store. A blank
// id is ErrInvalidRequest and an unknown id is ErrNotFound; the store reports
// a missing row as the zero order, so the absence is classified here. This is
// the read model consumed by task/view (S2) and by the surfaces.
func (m *Module) Order(ctx context.Context, orderID string) (api.Order, error) {
	id := strings.TrimSpace(orderID)
	if id == "" {
		return api.Order{}, fmt.Errorf("%w: order: order_id is required", api.ErrInvalidRequest)
	}
	order, err := m.orderStore.Get(ctx, id)
	if err != nil {
		if errors.Is(err, api.ErrStoreUnavailable) {
			return api.Order{}, err
		}
		return api.Order{}, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	if order.ID == "" {
		return api.Order{}, fmt.Errorf("%w: order: %s does not exist", api.ErrNotFound, id)
	}
	return order, nil
}

// Settle charges measured usage against the order's recorded price snapshot.
// It is the trusted in-process entry and writes no audit entry; AdminSettle is
// the audited administrator entry.
// PrepareRetry re-arms an intact hold for a task retry in place without ledger
// movement.
func (m *Module) PrepareRetry(ctx context.Context, req api.PrepareRetryRequest) (api.Order, error) {
	return m.orders.PrepareRetry(ctx, req)
}

func (m *Module) Settle(ctx context.Context, req api.SettleRequest) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{
		Kind:                 "settle",
		OrderID:              req.OrderID,
		InputTokens:          req.InputTokens,
		OutputTokens:         req.OutputTokens,
		CachedTokens:         req.CachedTokens,
		CacheWriteTokens:     req.CacheWriteTokens,
		ActualDurationMillis: req.ActualDurationMillis,
		ActualQuantity:       req.Quantity,
	})
}

// AdminSettle is the audited administrator usage settlement (the HTTP
// usage_settle action). The order update, its ledger rows and the
// billing.admin_usage_settle append share one store transaction; a same-actual
// replay of a settled order writes nothing and records no audit entry.
func (m *Module) AdminSettle(ctx context.Context, actorUserID string, req api.SettleRequest) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin usage settle")
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(req.OrderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_usage_settle",
		TargetType:  "billing_order",
		TargetID:    targetID,
		Summary: fmt.Sprintf("admin usage settle order %s input_tokens=%d output_tokens=%d cached_tokens=%d cache_write_tokens=%d actual_duration_ms=%d",
			targetID, req.InputTokens, req.OutputTokens, req.CachedTokens, req.CacheWriteTokens, req.ActualDurationMillis),
		RequestID: requestID,
		TraceID:   requestID,
		Metadata: map[string]string{
			// The usage keys deliberately avoid the substring "token": the audit
			// metadata scrubber redacts any key containing it, and these values
			// are counts (non-sensitive), not credentials.
			"order_id":           targetID,
			"usage_input":        strconv.FormatInt(req.InputTokens, 10),
			"usage_output":       strconv.FormatInt(req.OutputTokens, 10),
			"usage_cached":       strconv.FormatInt(req.CachedTokens, 10),
			"usage_cache_write":  strconv.FormatInt(req.CacheWriteTokens, 10),
			"actual_duration_ms": strconv.FormatInt(req.ActualDurationMillis, 10),
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:                 "settle",
		OrderID:              req.OrderID,
		ActorUserID:          actor,
		InputTokens:          req.InputTokens,
		OutputTokens:         req.OutputTokens,
		CachedTokens:         req.CachedTokens,
		CacheWriteTokens:     req.CacheWriteTokens,
		ActualDurationMillis: req.ActualDurationMillis,
		ActualQuantity:       req.Quantity,
		Then:                 m.auditThen(ctx, entry),
	})
}

// Refund returns the whole remaining hold to available. The order state
// machine enforces the whole-refund rule and the caller's idempotency key.
// This is the audited administrator entry: a successful first write appends
// billing.admin_refund in the same transaction as the order and ledger rows.
// The automatic refund scan reaches the order facade directly through the
// refund facade, so a system refund is not an administrator audit action. The
// command is built here (rather than through order.T.Refund) so the governance
// callback is carried into CommitTransitionThen.
func (m *Module) Refund(ctx context.Context, orderID string, amountMicrocredits int64, actorUserID, reason, idempotencyKey string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "refund")
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(orderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_refund",
		TargetType:  "billing_order",
		TargetID:    targetID,
		Summary:     fmt.Sprintf("admin refund order %s amount=%d", targetID, amountMicrocredits),
		Reason:      reason,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            targetID,
			"amount_microcredits": strconv.FormatInt(amountMicrocredits, 10),
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:           "refund",
		OrderID:        orderID,
		Microcredits:   amountMicrocredits,
		ActorUserID:    actor,
		Reason:         reason,
		IdempotencyKey: idempotencyKey,
		Then:           m.auditThen(ctx, entry),
	})
}

// MarkUncertain parks the order for human review. It is the trusted in-process
// entry and writes no audit entry; AdminMarkUncertain is the audited
// administrator entry.
func (m *Module) MarkUncertain(ctx context.Context, orderID, reason string) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{Kind: "uncertain", OrderID: orderID, Reason: reason})
}

// AdminMarkUncertain is the audited administrator variant of MarkUncertain.
// The guarded status update and the billing.admin_uncertain append share one
// store transaction; an order already in uncertain is a no-op and records no
// audit entry.
func (m *Module) AdminMarkUncertain(ctx context.Context, actorUserID, orderID, reason string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin uncertain")
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(orderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_uncertain",
		TargetType:  "billing_order",
		TargetID:    targetID,
		Summary:     fmt.Sprintf("admin mark order %s uncertain", targetID),
		Reason:      reason,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id": targetID,
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:    "uncertain",
		OrderID: orderID,
		Reason:  reason,
		Then:    m.auditThen(ctx, entry),
	})
}

// Restore is the administrator-only reversal of a whole refund. It requires a
// non-empty actor (the role check belongs to the surface/AdminResolve gate)
// and forwards the usage in req; the order facade recomputes the actual with
// the same formula and charge limits as Settle, charges it from available and
// moves the order back to settled. The HTTP surface gates Restore through its
// administrator path, while this check also guarantees a programmatic caller
// cannot restore anonymously. A successful restore appends
// billing.admin_restore in the same transaction as the order and its ledger
// row; a same-state replay of a settled order records no audit entry.
func (m *Module) Restore(ctx context.Context, actorUserID string, req api.SettleRequest) (api.Order, error) {
	actor, err := adminActor(actorUserID, "restore")
	if err != nil {
		return api.Order{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(req.OrderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_restore",
		TargetType:  "billing_order",
		TargetID:    targetID,
		Summary: fmt.Sprintf("admin restore order %s input_tokens=%d output_tokens=%d cached_tokens=%d cache_write_tokens=%d actual_duration_ms=%d",
			targetID, req.InputTokens, req.OutputTokens, req.CachedTokens, req.CacheWriteTokens, req.ActualDurationMillis),
		RequestID: requestID,
		TraceID:   requestID,
		Metadata: map[string]string{
			// Same non-sensitive count keys as AdminSettle; none contains "token"
			// so the audit metadata scrubber keeps the measured usage.
			"order_id":           targetID,
			"usage_input":        strconv.FormatInt(req.InputTokens, 10),
			"usage_output":       strconv.FormatInt(req.OutputTokens, 10),
			"usage_cached":       strconv.FormatInt(req.CachedTokens, 10),
			"usage_cache_write":  strconv.FormatInt(req.CacheWriteTokens, 10),
			"actual_duration_ms": strconv.FormatInt(req.ActualDurationMillis, 10),
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:                 "restore",
		OrderID:              req.OrderID,
		ActorUserID:          actor,
		InputTokens:          req.InputTokens,
		OutputTokens:         req.OutputTokens,
		CachedTokens:         req.CachedTokens,
		CacheWriteTokens:     req.CacheWriteTokens,
		ActualDurationMillis: req.ActualDurationMillis,
		Then:                 m.auditThen(ctx, entry),
	})
}

// AdminRestoreCharge is the administrator recovery decision "charge the declared
// amount after a refund" (D-1 / B11). It forwards the declared charge to the
// order facade: the refunded order is charged directly from available and
// moves to settled, all inside one order transaction with the audit append. A
// replay on an already settled order is a no-op handled by the facade. actor,
// reason and a positive amount are required; the audit entry references the
// billing_order target and the restore-charge action.
func (m *Module) AdminRestoreCharge(ctx context.Context, actorUserID, orderID string, amountMicrocredits int64, reason string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin restore-charge")
	if err != nil {
		return api.Order{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return api.Order{}, fmt.Errorf("%w: restore-charge: reason is required", api.ErrInvalidRequest)
	}
	if amountMicrocredits <= 0 {
		return api.Order{}, fmt.Errorf("%w: restore-charge: amount must be positive", api.ErrInvalidRequest)
	}
	if err := pricing.CheckNonNegativeMicrocredits(amountMicrocredits); err != nil {
		return api.Order{}, fmt.Errorf("restore-charge: %w", err)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(orderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionAdminRestoreCharge,
		TargetType:  api.AuditTargetBillingOrder,
		TargetID:    targetID,
		Summary:     fmt.Sprintf("admin restore-charge order %s amount=%d", targetID, amountMicrocredits),
		Reason:      reason,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            targetID,
			"amount_microcredits": strconv.FormatInt(amountMicrocredits, 10),
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:         "restore-charge",
		OrderID:      orderID,
		Microcredits: amountMicrocredits,
		ActorUserID:  actor,
		Reason:       reason,
		Then:         m.auditThen(ctx, entry),
	})
}

// AdminWaive is the administrator recovery decision "forgive the order"
// (D-1 / B11): the refund stands, no ledger movement is written, and the
// refunded order moves to the terminal waived status in the same transaction
// as the audit append. A replay on an already waived order is a no-op handled
// by the facade. actor and reason are required.
func (m *Module) AdminWaive(ctx context.Context, actorUserID, orderID, reason string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin waive")
	if err != nil {
		return api.Order{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return api.Order{}, fmt.Errorf("%w: waive: reason is required", api.ErrInvalidRequest)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	targetID := strings.TrimSpace(orderID)
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionAdminWaive,
		TargetType:  api.AuditTargetBillingOrder,
		TargetID:    targetID,
		Summary:     fmt.Sprintf("admin waive order %s", targetID),
		Reason:      reason,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id": targetID,
		},
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:        "waive",
		OrderID:     orderID,
		ActorUserID: actor,
		Reason:      reason,
		Then:        m.auditThen(ctx, entry),
	})
}

// RestoreChargeByReference is the programmatic recovery seam consumed by
// capability/task: the declared refunded order is charged directly from
// available and moves to settled, all inside one order transaction. Unlike
// AdminRestoreCharge this entry carries the caller's referenceKey, which lands
// in the ledger restore-charge reference and names the replay boundary; the
// task recovery record owns the governance audit entry. A replay on an already
// settled order is a no-op handled by the facade. actor, reason, a positive
// amount and a non-empty referenceKey are required.
func (m *Module) RestoreChargeByReference(ctx context.Context, actorUserID, orderID string, amountMicrocredits int64, reason, referenceKey string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "restore-charge by reference")
	if err != nil {
		return api.Order{}, err
	}
	reason = strings.TrimSpace(reason)
	referenceKey = strings.TrimSpace(referenceKey)
	switch {
	case reason == "":
		return api.Order{}, fmt.Errorf("%w: restore-charge: reason is required", api.ErrInvalidRequest)
	case referenceKey == "":
		return api.Order{}, fmt.Errorf("%w: restore-charge: reference key is required", api.ErrInvalidRequest)
	case amountMicrocredits <= 0:
		return api.Order{}, fmt.Errorf("%w: restore-charge: amount must be positive", api.ErrInvalidRequest)
	}
	if err := pricing.CheckNonNegativeMicrocredits(amountMicrocredits); err != nil {
		return api.Order{}, fmt.Errorf("restore-charge: %w", err)
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:           "restore-charge",
		OrderID:        orderID,
		Microcredits:   amountMicrocredits,
		ActorUserID:    actor,
		Reason:         reason,
		IdempotencyKey: referenceKey,
	})
}

// WaiveByReference is the programmatic recovery seam consumed by capability/task:
// the refund stands, no ledger movement is written, and the refunded order moves
// to the terminal waived status. Unlike AdminWaive this entry carries the
// caller's referenceKey; the task recovery record owns the governance audit
// entry. A replay on an already waived order is a no-op handled by the facade.
// actor, reason and a non-empty referenceKey are required.
func (m *Module) WaiveByReference(ctx context.Context, actorUserID, orderID, reason, referenceKey string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "waive by reference")
	if err != nil {
		return api.Order{}, err
	}
	reason = strings.TrimSpace(reason)
	referenceKey = strings.TrimSpace(referenceKey)
	switch {
	case reason == "":
		return api.Order{}, fmt.Errorf("%w: waive: reason is required", api.ErrInvalidRequest)
	case referenceKey == "":
		return api.Order{}, fmt.Errorf("%w: waive: reference key is required", api.ErrInvalidRequest)
	}
	return m.orders.Apply(ctx, order.Command{
		Kind:           "waive",
		OrderID:        orderID,
		ActorUserID:    actor,
		Reason:         reason,
		IdempotencyKey: referenceKey,
	})
}

// AdminResolve settles or refunds an uncertain order on an operator's behalf.
// The "settle" action is the explicit operator-declared override: it charges
// amountMicrocredits as declared (the hold and charge-limit ceilings still
// apply), does not consult usage or the billing-mode formulas, does not require
// usage_available, and marks the order UsageAvailable=false. It is the only
// declared settlement bypass; normal settlement goes through Settle.
//
// The "refund" action is a whole-order refund and must carry a caller
// idempotency key. AdminResolve keeps its wire signature, so the key is
// derived deterministically from the operator request (actor, order, amount
// and note): repeating the same request replays the same refund, while a
// different note or amount is a different key and is refused once refunded.
// The ledger reference is "order:<id>:refund:admin:...".
func (m *Module) AdminResolve(ctx context.Context, actorUserID, orderID, action string, amountMicrocredits int64, note string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin resolve")
	if err != nil {
		return api.Order{}, err
	}
	if strings.TrimSpace(note) == "" {
		return api.Order{}, fmt.Errorf("%w: admin resolve: note is required", api.ErrInvalidRequest)
	}
	if action != "settle" && action != "refund" {
		return api.Order{}, fmt.Errorf("%w: admin action %q is not settle or refund", api.ErrInvalidRequest, action)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Order{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_resolve",
		TargetType:  "billing_order",
		TargetID:    orderID,
		Summary:     fmt.Sprintf("admin resolve %s order %s amount=%d", action, orderID, amountMicrocredits),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"admin_action":        action,
			"amount_microcredits": strconv.FormatInt(amountMicrocredits, 10),
			"order_id":            orderID,
		},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	switch action {
	case "settle":
		return m.orders.Apply(ctx, order.Command{
			Kind:              "settle",
			OrderID:           orderID,
			HasDeclaredActual: true,
			DeclaredActual:    amountMicrocredits,
			ActorUserID:       actor,
			Reason:            note,
			Then:              then,
		})
	default:
		// The refund branch goes straight to the order facade with the derived
		// idempotency key so the audit callback is not lost on the way through
		// Module.Refund (which is the non-audited, shared refund entry point).
		return m.orders.Apply(ctx, order.Command{
			Kind:           "refund",
			OrderID:        orderID,
			Microcredits:   amountMicrocredits,
			ActorUserID:    actor,
			Reason:         note,
			IdempotencyKey: adminRefundKey(actor, orderID, amountMicrocredits, note),
			Then:           then,
		})
	}
}

// adminRefundKey derives the deterministic idempotency key of an
// AdminResolve "refund". The operator request is the caller here: the same
// actor, order, amount and note always maps to the same key, so a retry of the
// request is the same refund and a different request cannot reuse the key.
func adminRefundKey(actorUserID, orderID string, amount int64, note string) string {
	digest := sha256.Sum256([]byte(note))
	return fmt.Sprintf("admin:%s:%s:%d:%x", actorUserID, orderID, amount, digest[:8])
}

// Account returns one balance snapshot.
func (m *Module) Account(ctx context.Context, userID string) (api.Account, error) {
	return m.wallet.Account(ctx, userID)
}

// Ledger pages one user's entries; "income" is the seven-type aggregate.
func (m *Module) Ledger(ctx context.Context, userID, entryType string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	return m.wallet.Ledger(ctx, userID, entryType, limit, offset)
}

// Redeem claims one 32-character redeem code.
func (m *Module) Redeem(ctx context.Context, userID, code, clientIP string) (api.Account, error) {
	result, err := m.wallet.Apply(ctx, api.WalletCommand{Kind: "redeem", UserID: userID, Code: code, ClientIP: clientIP})
	if err != nil {
		return api.Account{}, err
	}
	return result.Account, nil
}

// CreateRedeemBatch generates at most 5000 codes. expiresAt is optional: the
// zero time means the batch never expires; a non-zero instant must be in the
// future. The plaintext codes are returned once in RedeemBatch.Codes and are
// never stored; expiry is batch-level and enforced by the claim update.
func (m *Module) CreateRedeemBatch(ctx context.Context, actorUserID string, amountMicrocredits int64, count int, note string, expiresAt time.Time) (api.RedeemBatch, error) {
	actor, err := adminActor(actorUserID, "create redeem batch")
	if err != nil {
		return api.RedeemBatch{}, err
	}
	batchID, err := m.newID()
	if err != nil {
		return api.RedeemBatch{}, err
	}
	requestID, err := m.newID()
	if err != nil {
		return api.RedeemBatch{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.redeem_batch_create",
		TargetType:  "redeem_batch",
		TargetID:    batchID,
		Summary:     fmt.Sprintf("create redeem batch %d codes x %d microcredits", count, amountMicrocredits),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"count":               strconv.Itoa(count),
			"amount_microcredits": strconv.FormatInt(amountMicrocredits, 10),
			"batch_id":            batchID,
		},
	}
	if !expiresAt.IsZero() {
		entry.Metadata["expires_at"] = expiresAt.UTC().Format(time.RFC3339)
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	result, err := m.wallet.Apply(ctx, api.WalletCommand{
		Kind:         "batch",
		ActorUserID:  actor,
		Microcredits: amountMicrocredits,
		Count:        count,
		Note:         note,
		BatchID:      batchID,
		ExpiresAt:    expiresAt,
		Then:         then,
	})
	if err != nil {
		return api.RedeemBatch{}, err
	}
	return result.Batch, nil
}

// AdminGrant credits (or docks) an administrator adjustment.
func (m *Module) AdminGrant(ctx context.Context, actorUserID, userID string, amountMicrocredits int64, memo string) (api.Account, error) {
	actor, err := adminActor(actorUserID, "admin grant")
	if err != nil {
		return api.Account{}, err
	}
	if strings.TrimSpace(memo) == "" {
		return api.Account{}, fmt.Errorf("%w: admin grant: memo is required", api.ErrInvalidRequest)
	}
	if strings.TrimSpace(userID) == "" {
		return api.Account{}, fmt.Errorf("%w: admin grant: user_id is required", api.ErrInvalidRequest)
	}
	if err := pricing.CheckSignedMicrocredits(amountMicrocredits); err != nil {
		return api.Account{}, fmt.Errorf("admin grant: %w", err)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.Account{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.admin_grant",
		TargetType:  "billing_user",
		TargetID:    userID,
		Summary:     fmt.Sprintf("admin grant %d microcredits to %s", amountMicrocredits, userID),
		Reason:      memo,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"amount_microcredits": strconv.FormatInt(amountMicrocredits, 10),
			"user_id":             userID,
		},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	result, err := m.wallet.Apply(ctx, api.WalletCommand{
		Kind:         "grant",
		UserID:       userID,
		ActorUserID:  actor,
		Microcredits: amountMicrocredits,
		Note:         memo,
		Then:         then,
	})
	if err != nil {
		return api.Account{}, err
	}
	return result.Account, nil
}

// CreditTopup lands one paid top-up on the wallet ledger through the injected
// Ledger port. The reference key is "payment:<orderID>": the unique index
// makes a repeat call apply nothing a second time and report AlreadyCredited,
// so a callback retry or a reconciliation repair cannot double-credit. The
// payment capability owns the checkout, the callback and the reconciliation;
// billing only owns the ledger movement.
func (m *Module) CreditTopup(ctx context.Context, entry api.TopupEntry) (api.TopupResult, error) {
	if strings.TrimSpace(entry.UserID) == "" || strings.TrimSpace(entry.ReferenceKey) == "" {
		return api.TopupResult{}, fmt.Errorf("%w: credit topup: user_id and reference_key are required", api.ErrInvalidRequest)
	}
	if err := pricing.CheckNonNegativeMicrocredits(entry.AmountMicrocredits); err != nil {
		return api.TopupResult{}, fmt.Errorf("credit topup: %w", err)
	}
	id, err := m.newID()
	if err != nil {
		return api.TopupResult{}, err
	}
	ledgerEntry := api.LedgerEntry{
		ID:           id,
		UserID:       entry.UserID,
		EntryType:    "payment_topup",
		ReferenceKey: entry.ReferenceKey,
		OrderID:      entry.OrderID,
		Memo:         entry.Memo,
		CreatedAt:    m.now().UTC(),
	}
	ledgerEntry.AmountMicrocredits = entry.AmountMicrocredits
	account, applied, err := m.ledger.Apply(ctx, ledgerEntry, ledgerEntry.AmountMicrocredits, 0)
	if err != nil {
		return api.TopupResult{}, fmt.Errorf("%w: apply topup ledger: %v", api.ErrStoreUnavailable, err)
	}
	return api.TopupResult{
		AvailableMicrocredits: account.AvailableMicrocredits,
		AlreadyCredited:       !applied,
	}, nil
}

// CreditCommission applies one affiliate commission credit through the wallet's
// single ledger landing point. Billing remains the only writer of
// credit_accounts / credit_ledger_entries; the entry type stays billing's
// referral_commission vocabulary.
func (m *Module) CreditCommission(ctx context.Context, req api.CommissionCreditRequest) (api.CommissionCreditResult, error) {
	return m.wallet.CreditCommission(ctx, req)
}

// CreditBonus applies one signup / check-in marketing grant through the wallet's
// single ledger landing point. Billing remains the only writer of
// credit_accounts / credit_ledger_entries; the bonus entry type stays billing's
// vocabulary, and the bonus row is never counted in the payment_topup recharge
// total.
func (m *Module) CreditBonus(ctx context.Context, req api.BonusCreditRequest) (api.BonusCreditResult, error) {
	return m.wallet.CreditBonus(ctx, req)
}

// ReverseCredits applies one paid top-up reversal through the wallet facade.
// The deduction, the ledger row and the audit entry land in the store's single
// transaction; an insufficient balance refuses the whole write with no ledger
// or audit residue, and a replay under the same reference key returns the
// already-reversed snapshot. The payment capability owns the refund decision
// and the reconciliation; billing owns the fail-closed ledger movement, the
// audit attribution and the balance invariant.
func (m *Module) ReverseCredits(ctx context.Context, req api.ReversalEntry) (api.ReversalResult, error) {
	actor, err := adminActor(req.ActorUserID, "top-up reversal")
	if err != nil {
		return api.ReversalResult{}, err
	}
	switch {
	case strings.TrimSpace(req.UserID) == "":
		return api.ReversalResult{}, fmt.Errorf("%w: reversal: user_id is required", api.ErrInvalidRequest)
	case strings.TrimSpace(req.OrderID) == "":
		return api.ReversalResult{}, fmt.Errorf("%w: reversal: order_id is required", api.ErrInvalidRequest)
	case strings.TrimSpace(req.ReferenceKey) == "":
		return api.ReversalResult{}, fmt.Errorf("%w: reversal: reference_key is required", api.ErrInvalidRequest)
	case strings.TrimSpace(req.Reason) == "":
		return api.ReversalResult{}, fmt.Errorf("%w: reversal: reason is required", api.ErrInvalidRequest)
	case req.AmountMicrocredits <= 0:
		return api.ReversalResult{}, fmt.Errorf("%w: reversal: amount must be positive", api.ErrInvalidRequest)
	}
	if err := pricing.CheckNonNegativeMicrocredits(req.AmountMicrocredits); err != nil {
		return api.ReversalResult{}, fmt.Errorf("reversal: %w", err)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.ReversalResult{}, err
	}
	auditEntry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionTopupReversal,
		TargetType:  "billing_user",
		TargetID:    strings.TrimSpace(req.UserID),
		Summary:     fmt.Sprintf("reverse %d microcredits from %s for order %s", req.AmountMicrocredits, req.UserID, req.OrderID),
		Reason:      strings.TrimSpace(req.Reason),
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            strings.TrimSpace(req.OrderID),
			"amount_microcredits": strconv.FormatInt(req.AmountMicrocredits, 10),
		},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, auditEntry) }
	return m.wallet.ReverseCredits(ctx, req, then)
}

// Patrol is the operations entry point: it counts every in-flight order past
// its capability's patrol clock (15 minutes by default). It is an alarm only.
func (m *Module) Patrol(ctx context.Context, now time.Time) (order.ReviewStats, error) {
	return m.orders.ReviewStale(ctx, now)
}

// ScanRefunds is the automatic refund entry point: it selects orders old
// enough (40 minutes by default), failed without media recovery, not backing
// off and still holding credits.
func (m *Module) ScanRefunds(ctx context.Context, now time.Time) (refund.ScanResult, error) {
	return m.refunds.Scan(ctx, now)
}

// ApplyRefund releases one scanned candidate. Retry state goes to the injected
// Backoff port, so a second instance makes the same decision.
func (m *Module) ApplyRefund(ctx context.Context, req refund.Request) error {
	return m.refunds.Refund(ctx, req)
}

// AdminLedger pages the cross-user ledger for the administrator surface.
func (m *Module) AdminLedger(ctx context.Context, query api.LedgerQuery) (api.LedgerPage, error) {
	return m.records.AdminLedger(ctx, query)
}

// ListRedeemBatches pages redeem batches with derived status for the
// administrator surface.
func (m *Module) ListRedeemBatches(ctx context.Context, query api.RedeemBatchQuery) (api.RedeemBatchPage, error) {
	return m.records.ListRedeemBatches(ctx, query)
}

// ListRedeemCodes pages the codes of one redeem batch for the administrator
// surface.
func (m *Module) ListRedeemCodes(ctx context.Context, batchID string, query api.RedeemCodeQuery) (api.RedeemCodePage, error) {
	return m.records.ListRedeemCodes(ctx, batchID, query)
}

// GetRedeemCode reads one code detail for the administrator surface.
func (m *Module) GetRedeemCode(ctx context.Context, codeID string) (api.RedeemCode, error) {
	return m.records.GetRedeemCode(ctx, codeID)
}

// ListBillingOrders pages the administrator billing order list.
func (m *Module) ListBillingOrders(ctx context.Context, query api.BillingOrderQuery) (api.BillingOrderPage, error) {
	return m.records.ListBillingOrders(ctx, query)
}

// OrdersByIDs reads the orders for the normalized IDs in one batch. Unknown
// IDs are omitted; the caller aligns the returned rows to the requested IDs.
func (m *Module) OrdersByIDs(ctx context.Context, ids []string) ([]api.Order, error) {
	return m.records.OrdersByIDs(ctx, ids)
}

// OrderMetrics aggregates the administrator cost/profit overview from the frozen
// order and cost snapshots; it reads no catalog and builds no totals table.
func (m *Module) OrderMetrics(ctx context.Context, query api.OrderMetricsQuery) (api.OrderMetricsResult, error) {
	return m.records.OrderMetrics(ctx, query)
}

// AdminAccounts projects balance snapshots for a bounded set of user IDs from
// billing-owned account rows only.
func (m *Module) AdminAccounts(ctx context.Context, userIDs []string) (map[string]api.Account, error) {
	return m.accounts.Snapshots(ctx, userIDs)
}

// AdminTotalsByUserIDs projects the recharge/consumption totals of a bounded
// set of user IDs, aggregated from the ledger on read.
func (m *Module) AdminTotalsByUserIDs(ctx context.Context, userIDs []string) (map[string]api.AdminUserTotals, error) {
	return m.accounts.Totals(ctx, userIDs)
}

// TotalAvailableMicrocredits returns the cross-user aggregate available balance
// behind the administrator overview balance total.
func (m *Module) TotalAvailableMicrocredits(ctx context.Context) (int64, error) {
	return m.accounts.OverviewTotal(ctx)
}

// DisableRedeemBatch disables one unredeemed batch and its unredeemed codes,
// audited in the same transaction.
func (m *Module) DisableRedeemBatch(ctx context.Context, actorUserID, batchID, note string) (api.RedeemBatch, error) {
	actor, err := adminActor(actorUserID, "disable redeem batch")
	if err != nil {
		return api.RedeemBatch{}, err
	}
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return api.RedeemBatch{}, fmt.Errorf("%w: batch_id is required", api.ErrInvalidRequest)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.RedeemBatch{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.redeem_batch_disable",
		TargetType:  "redeem_batch",
		TargetID:    batchID,
		Summary:     fmt.Sprintf("disable redeem batch %s", batchID),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata:    map[string]string{"batch_id": batchID},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	return m.shop.DisableBatchThen(ctx, batchID, actor, note, m.now().UTC(), then)
}

// DisableRedeemCode disables one unredeemed code, audited in the same transaction.
func (m *Module) DisableRedeemCode(ctx context.Context, actorUserID, codeID, note string) (api.RedeemCode, error) {
	actor, err := adminActor(actorUserID, "disable redeem code")
	if err != nil {
		return api.RedeemCode{}, err
	}
	codeID = strings.TrimSpace(codeID)
	if codeID == "" {
		return api.RedeemCode{}, fmt.Errorf("%w: code id is required", api.ErrInvalidRequest)
	}
	requestID, err := m.newID()
	if err != nil {
		return api.RedeemCode{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "billing.redeem_code_disable",
		TargetType:  "redeem_code",
		TargetID:    codeID,
		Summary:     fmt.Sprintf("disable redeem code %s", codeID),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata:    map[string]string{"code_id": codeID},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	return m.shop.DisableCodeThen(ctx, codeID, actor, note, m.now().UTC(), then)
}

// AdminResolveBatch applies AdminResolve to a batch of orders, one outcome per
// item. Each success audits its own order write; a failed item is recorded and
// does not roll back the others.
func (m *Module) AdminResolveBatch(ctx context.Context, actorUserID string, items []api.ResolveItem) (api.ResolveBatchResult, error) {
	actor, err := adminActor(actorUserID, "admin resolve batch")
	if err != nil {
		return api.ResolveBatchResult{}, err
	}
	result := api.ResolveBatchResult{Outcomes: make([]api.ResolveOutcome, 0, len(items))}
	for _, item := range items {
		outcome := api.ResolveOutcome{
			OrderID:            strings.TrimSpace(item.OrderID),
			Action:             strings.TrimSpace(item.Action),
			AmountMicrocredits: item.AmountMicrocredits,
		}
		_, resolveErr := m.AdminResolve(ctx, actor, outcome.OrderID, outcome.Action, item.AmountMicrocredits, item.Note)
		switch {
		case resolveErr == nil:
			switch outcome.Action {
			case "refund":
				outcome.Status = "refunded"
				result.Refunded++
			default:
				outcome.Status = "settled"
				result.Settled++
			}
		case errors.Is(resolveErr, api.ErrNotFound), errors.Is(resolveErr, api.ErrIllegalTransition):
			outcome.Status = "skipped"
			outcome.Message = resolveErr.Error()
			result.Skipped++
		default:
			outcome.Status = "failed"
			outcome.Message = resolveErr.Error()
			result.Failed++
		}
		result.Outcomes = append(result.Outcomes, outcome)
	}
	return result, nil
}

// CreditPolicy reads the current credit policy document and its revision.
func (m *Module) CreditPolicy(ctx context.Context) (api.CreditPolicy, int64, error) {
	return m.policy.CreditPolicy(ctx)
}

// SaveCreditPolicy validates, normalizes and persists one credit policy
// document under CAS. The persistence port (backed by policysettings) owns
// CAS and audit persistence.
func (m *Module) SaveCreditPolicy(ctx context.Context, actorUserID string, p api.CreditPolicy, expectedRevision int64) (int64, error) {
	actor, err := adminActor(actorUserID, "save credit policy")
	if err != nil {
		return 0, err
	}
	return m.policy.SaveCreditPolicy(ctx, actor, p, expectedRevision)
}

// ResetCreditPolicy restores the built-in default credit policy under CAS.
func (m *Module) ResetCreditPolicy(ctx context.Context, actorUserID string, expectedRevision int64) (int64, error) {
	actor, err := adminActor(actorUserID, "reset credit policy")
	if err != nil {
		return 0, err
	}
	return m.policy.ResetCreditPolicy(ctx, actor, expectedRevision)
}
