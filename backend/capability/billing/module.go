package billing

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/order"
	"bashart/backend/capability/billing/payment"
	"bashart/backend/capability/billing/pricing"
	"bashart/backend/capability/billing/referral"
	"bashart/backend/capability/billing/refund"
	"bashart/backend/capability/billing/wallet"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/tx"
)

// Module is the billing aggregate. It holds one immutable facade per invariant
// subpackage and implements api.Quoter, api.OrderManager, api.Wallet and
// api.Pay by forwarding, so a use case never reaches a subpackage directly.
type Module struct {
	pricing *pricing.T
	wallet  *wallet.T
	orders  *order.T
	// orderStore is the order read seam (api.Orders.Get): the read model
	// Order must not go through the order facade, whose exported method budget
	// is reserved for the transitions (G1). It is the same store the order
	// facade writes through.
	orderStore api.Orders
	// paymentStore is the payment_orders seam used by the maintenance close
	// (Expired + Advance); the payment facade keeps its three exported methods.
	paymentStore api.Payments
	refunds      *refund.T
	payments     *payment.T
	referrals    *referral.T
	audit        auditmodel.Sink
	newID        func() (string, error)
	// now and provider support the durable payment-notification inbox: the
	// first failed callback is stamped and keyed here, outside the payment
	// facade, whose exported method budget stays at its three methods.
	now      func() time.Time
	provider string
}

// New is the only constructor of the billing capability.
func New(deps api.Deps) (*Module, error) {
	if err := validate(deps); err != nil {
		return nil, err
	}
	pricingT, err := pricing.New(pricing.Deps{})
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
	referralT, err := referral.New(referral.Deps{
		Profiles: deps.Profiles,
		Ledger:   deps.Ledger,
		Now:      deps.Now,
		NewID:    deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	paymentT, err := payment.New(payment.Deps{
		Payments:  deps.Payments,
		Shop:      deps.Shop,
		Gateway:   deps.Gateway,
		Patrol:    deps.Patrol,
		Referrals: paymentReferral{referral: referralT},
		Provider:  deps.Provider,
		Now:       deps.Now,
		NewID:     deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		pricing:      pricingT,
		wallet:       walletT,
		orders:       orderT,
		orderStore:   deps.Orders,
		paymentStore: deps.Payments,
		refunds:      refundT,
		payments:     paymentT,
		referrals:    referralT,
		audit:        deps.Audit,
		newID:        deps.NewID,
		now:          deps.Now,
		provider:     deps.Provider,
	}, nil
}

// paymentReferral adapts the referral facade onto the payment callback's
// commission port. Payment never imports the referral package; the commission
// rule (binding lookup, rate, one reference per order) stays in referral.
type paymentReferral struct {
	referral *referral.T
}

func (p paymentReferral) CommissionForOrder(ctx context.Context, orderID, referredUserID string, baseMicrocredits big.Int) error {
	return p.referral.CommissionForOrder(ctx, orderID, referredUserID, baseMicrocredits)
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
	case deps.Payments == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Payments is required")
	case deps.Gateway == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Gateway is required")
	case deps.Profiles == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Profiles is required")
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
func (m *Module) Quote(ctx context.Context, req api.QuoteRequest) (api.Quote, error) {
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
		Summary:     fmt.Sprintf("admin reserve order %s for user %s amount=%s", orderID, req.UserID, req.Microcredits.String()),
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            orderID,
			"user_id":             req.UserID,
			"amount_microcredits": req.Microcredits.String(),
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
func (m *Module) Settle(ctx context.Context, req api.SettleRequest) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{
		Kind:                 "settle",
		OrderID:              req.OrderID,
		InputTokens:          req.InputTokens,
		OutputTokens:         req.OutputTokens,
		CachedTokens:         req.CachedTokens,
		CacheWriteTokens:     req.CacheWriteTokens,
		ActualDurationMillis: req.ActualDurationMillis,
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
func (m *Module) Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason, idempotencyKey string) (api.Order, error) {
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
		Summary:     fmt.Sprintf("admin refund order %s amount=%s", targetID, amountMicrocredits.String()),
		Reason:      reason,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"order_id":            targetID,
			"amount_microcredits": amountMicrocredits.String(),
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
func (m *Module) AdminResolve(ctx context.Context, actorUserID, orderID, action string, amountMicrocredits big.Int, note string) (api.Order, error) {
	actor, err := adminActor(actorUserID, "admin resolve")
	if err != nil {
		return api.Order{}, err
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
		Summary:     fmt.Sprintf("admin resolve %s order %s amount=%s", action, orderID, amountMicrocredits.String()),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"admin_action":        action,
			"amount_microcredits": amountMicrocredits.String(),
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
func adminRefundKey(actorUserID, orderID string, amount big.Int, note string) string {
	digest := sha256.Sum256([]byte(note))
	return fmt.Sprintf("admin:%s:%s:%s:%x", actorUserID, orderID, amount.String(), digest[:8])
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

// CreateRedeemBatch generates at most 5000 codes.
func (m *Module) CreateRedeemBatch(ctx context.Context, actorUserID string, amountMicrocredits big.Int, count int, note string) (api.RedeemBatch, error) {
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
		Summary:     fmt.Sprintf("create redeem batch %d codes x %s microcredits", count, amountMicrocredits.String()),
		Reason:      note,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"count":               strconv.Itoa(count),
			"amount_microcredits": amountMicrocredits.String(),
			"batch_id":            batchID,
		},
	}
	then := func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
	result, err := m.wallet.Apply(ctx, api.WalletCommand{
		Kind:         "batch",
		ActorUserID:  actor,
		Microcredits: amountMicrocredits,
		Count:        count,
		Note:         note,
		BatchID:      batchID,
		Then:         then,
	})
	if err != nil {
		return api.RedeemBatch{}, err
	}
	return result.Batch, nil
}

// AdminGrant credits (or docks) an administrator adjustment.
func (m *Module) AdminGrant(ctx context.Context, actorUserID, userID string, amountMicrocredits big.Int, memo string) (api.Account, error) {
	actor, err := adminActor(actorUserID, "admin grant")
	if err != nil {
		return api.Account{}, err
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
		Summary:     fmt.Sprintf("admin grant %s microcredits to %s", amountMicrocredits.String(), userID),
		Reason:      memo,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"amount_microcredits": amountMicrocredits.String(),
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

// CreateOrder starts one top-up checkout.
func (m *Module) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	return m.payments.CreateOrder(ctx, userID, productID, idempotencyKey)
}

// HandleNotify credits a paid top-up exactly once. A retryable failure is also
// recorded in the durable payment-notification inbox (or the existing row for
// the same event is updated), so the maintenance retry can replay the callback
// without the provider sending it again. A success writes no inbox row, and a
// definitive refusal (bad signature, malformed request, unknown order, illegal
// transition, refund/limit cap) is never retried. The original error is
// returned; only an inbox write failure replaces it with a classified store
// error.
func (m *Module) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	order, err := m.payments.HandleNotify(ctx, notification)
	if err == nil {
		return order, nil
	}
	if !notifyRetryableError(err) {
		return api.PaymentOrder{}, err
	}
	provider, eventID := m.notificationInboxKey(notification)
	if provider == "" || eventID == "" {
		// No durable key to store the callback under; the provider can still
		// redeliver it. Return the original failure rather than inventing one.
		return api.PaymentOrder{}, err
	}
	at := m.now()
	previous, attemptsErr := m.paymentStore.NotificationAttempts(ctx, provider, eventID)
	if attemptsErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: read notification attempts: %v", api.ErrStoreUnavailable, attemptsErr)
	}
	attempts := previous + 1
	nextAttemptAt, ok := payment.NextNotifyAttempt(attempts, at)
	if !ok {
		nextAttemptAt = time.Time{}
	}
	stored := notification
	stored.Provider = provider
	stored.EventID = eventID
	id, idErr := m.newID()
	if idErr != nil {
		return api.PaymentOrder{}, idErr
	}
	if recordErr := m.paymentStore.RecordNotificationFailure(ctx, id, stored, attempts, nextAttemptAt, notifyErrorText(err), at); recordErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
	}
	return api.PaymentOrder{}, err
}

// RetryPaymentNotifications replays the failed provider callbacks that are due
// at now, at most limit rows (a non-positive limit means the default batch).
// Each row goes directly to the payment facade's HandleNotify, not through
// Module.HandleNotify, so a failed retry updates the inbox exactly once. A
// success marks the row processed; a retryable failure advances the attempt
// count and next attempt time; a definitive refusal or the twentieth failed
// attempt retires the row as exhausted. A per-notification failure is recorded
// on its row and does not fail the sweep. The first return value is the number
// of rows processed to paid/closed; only a store failure aborts the sweep and
// is returned as an error.
func (m *Module) RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = notifyRetryBatch
	}
	due, err := m.paymentStore.DueNotifications(ctx, now, limit)
	if err != nil {
		return 0, fmt.Errorf("%w: due notifications: %v", api.ErrStoreUnavailable, err)
	}
	processed := 0
	for _, notification := range due {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		_, handleErr := m.payments.HandleNotify(ctx, notification)
		if handleErr == nil {
			if markErr := m.paymentStore.MarkNotificationProcessed(ctx, notification.Provider, notification.EventID); markErr != nil {
				return processed, fmt.Errorf("%w: mark notification processed: %v", api.ErrStoreUnavailable, markErr)
			}
			processed++
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		attempts := notification.Attempts + 1
		nextAttemptAt, ok := payment.NextNotifyAttempt(attempts, now)
		if !ok || !notifyRetryableError(handleErr) {
			nextAttemptAt = time.Time{}
		}
		id, idErr := m.newID()
		if idErr != nil {
			return processed, idErr
		}
		if recordErr := m.paymentStore.RecordNotificationFailure(ctx, id, notification, attempts, nextAttemptAt, notifyErrorText(handleErr), now); recordErr != nil {
			return processed, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
		}
	}
	return processed, nil
}

// notifyRetryBatch is the default number of due notifications one retry sweep
// handles when the caller does not set a positive limit.
const notifyRetryBatch = 32

// notifyErrorLimit bounds the text kept in payment_notifications.last_error.
const notifyErrorLimit = 1024

// notificationInboxKey resolves the durable inbox key of a callback: the
// provider (configured provider when the callback does not name one) and the
// event id, or the provider order id when the callback carries no event id.
func (m *Module) notificationInboxKey(notification api.Notification) (provider, eventID string) {
	provider = strings.TrimSpace(notification.Provider)
	if provider == "" {
		provider = strings.TrimSpace(m.provider)
	}
	eventID = strings.TrimSpace(notification.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(notification.ProviderOrderID)
	}
	return provider, eventID
}

// notifyRetryableError classifies a callback failure: only the definitive
// refusals are final. A store outage and any unclassified upstream error stay
// retryable, so an ambiguous payment callback is never dropped.
func notifyRetryableError(err error) bool {
	for _, final := range []error{
		api.ErrInvalidRequest, api.ErrSignatureInvalid, api.ErrNotFound,
		api.ErrIllegalTransition, api.ErrRefundExceeds, api.ErrLimitExceeded,
	} {
		if errors.Is(err, final) {
			return false
		}
	}
	return true
}

// notifyErrorText renders the last error for the inbox row, capped at 1024
// runes so one failure cannot bloat the row.
func notifyErrorText(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if runes := []rune(text); len(runes) > notifyErrorLimit {
		text = string(runes[:notifyErrorLimit])
	}
	return text
}

// Reconcile runs the T+1 comparison of one day.
func (m *Module) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	return m.payments.Reconcile(ctx, day)
}

// ExportCSV renders the reconciliation rows of one day. Every field is
// sanitized so a spreadsheet cannot evaluate it as a formula.
func (m *Module) ExportCSV(ctx context.Context, day string) ([]byte, error) {
	report, err := m.payments.Reconcile(ctx, day)
	if err != nil {
		return nil, err
	}
	var builder strings.Builder
	writer := csv.NewWriter(&builder)
	rows := make([][]string, 0, len(report.Items)+1)
	rows = append(rows, []string{"day", "kind", "payment_order_id", "detail"})
	for _, item := range report.Items {
		parts := strings.SplitN(item, "|", 3)
		row := []string{report.Day, "", "", ""}
		for i := 0; i < len(parts) && i < 3; i++ {
			row[i+1] = parts[i]
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		for i := range row {
			row[i] = csvField(row[i])
		}
		if err := writer.Write(row); err != nil {
			return nil, fmt.Errorf("%w: csv row: %v", api.ErrStoreUnavailable, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("%w: csv flush: %v", api.ErrStoreUnavailable, err)
	}
	return []byte(builder.String()), nil
}

// csvField neutralizes leading characters a spreadsheet would treat as a
// formula (=, +, -, @, tab, carriage return). Leading whitespace, BOM and
// control characters are stripped before the decision, and a field carrying a
// tab/CR/LF anywhere is quoted as well, so " =HYPERLINK(...)" or a BOM-prefixed
// payload cannot bypass the defense.
func csvField(value string) string {
	if value == "" {
		return value
	}
	candidate := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	if candidate == "" {
		return value
	}
	switch candidate[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	if strings.ContainsAny(value, "\t\r\n") {
		return "'" + value
	}
	return value
}

// BindReferral binds one referred user to a referral code.
func (m *Module) BindReferral(ctx context.Context, code, referredUserID string) (string, error) {
	return m.referrals.Bind(ctx, referral.BindRequest{Code: code, ReferredUserID: referredUserID})
}

// ReferralCommission computes and credits the commission of one order.
func (m *Module) ReferralCommission(ctx context.Context, req referral.CommissionRequest) (referral.Amount, error) {
	return m.referrals.Commission(ctx, req)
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

// CloseExpiredOrders closes unpaid top-up checkouts older than the payment
// window and returns their reserved stock. It is the maintenance entry point
// (maintenance schedules it): the store's Expired query selects oldest-first and the
// conditional Advance moves only a still-pending row, so a concurrent close or
// a late paid callback can never be overwritten.
func (m *Module) CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error) {
	rows, err := m.paymentStore.Expired(ctx, now.Add(-payment.PendingPaymentTTL), limit)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	closed := 0
	for _, row := range rows {
		updated := row
		updated.Status = payment.StatusClosed
		updated.StockReserved = false
		updated.UpdatedAt = now
		if _, err := m.paymentStore.Advance(ctx, updated, payment.StatusPending); err != nil {
			if errors.Is(err, api.ErrIllegalTransition) {
				continue
			}
			return closed, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
		}
		closed++
	}
	return closed, nil
}
