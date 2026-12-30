// axis: payment.refund | root: T

// Package refund runs the administrator order reversal: the paid -> refunding ->
// refunded state machine and the storage-entitlement reclaim. It declares its
// own narrow ports; the module root wires the api.Deps ports onto these local
// interfaces. Storage product orders reclaim their issued entitlement; credits
// orders reverse their credited microcredits through the billing ledger seam.
package refund

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/refund/internal"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// orders is the payment_orders persistence seam the refund axis owns. Methods
// mirror the api.Payments port without naming it.
type orders interface {
	FindByID(ctx context.Context, orderID string) (api.PaymentOrder, error)
	// AdvanceThen moves a paid order into the refunding intermediate state and
	// rides the initiate audit entry on the same transaction.
	AdvanceThen(ctx context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error)
	// AdvanceRefunded closes a refunding order into the refunded terminal state,
	// writing the refunded_at/by/reason facts and riding the completion audit
	// entry on the same transaction.
	AdvanceRefunded(ctx context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error)
}

// shop reads the top-up product catalogue to resolve the product kind.
type shop interface {
	Product(ctx context.Context, productID string) (api.Product, error)
}

// reclaimer is the storage entitlement reclaim seam. It is optional like the
// issuance grant seam: a nil port means storage orders cannot be refunded yet.
type reclaimer interface {
	RevokeStorageGrant(ctx context.Context, request api.StorageGrantReclaimRequest) error
}

// reverser is the billing top-up reversal seam. It is optional: a nil port
// means credits orders cannot be refunded yet, so the refund fails closed at
// the use site instead of leaving a balance that nobody reverses.
type reverser interface {
	ReverseCredits(ctx context.Context, entry billingapi.ReversalEntry) (billingapi.ReversalResult, error)
}

// Deps is the refund facade's dependency statement: two narrow ports, the
// optional reclaim and reversal seams, the governance audit sink and the
// injected pure functions. There is no option bag and no post-construction
// injection.
type Deps struct {
	Orders    orders
	Shop      shop
	Reclaimer reclaimer
	Reverser  reverser
	// Audit receives the governance entry of a refund state change inside the
	// write's own transaction. Required: a refund must never run unaudited, so
	// New refuses a nil sink instead of skipping the append.
	Audit auditmodel.Sink
	// Now is injected so every timestamp is deterministic in tests.
	Now func() time.Time
	// NewID mints audit entry identities (UUIDv7 in prod).
	NewID func() (string, error)
}

// T is the refund reversal facade. It holds no state beyond the immutable Deps.
type T struct {
	orders    orders
	shop      shop
	reclaimer reclaimer
	reverser  reverser
	audit     auditmodel.Sink
	now       func() time.Time
	newID     func() (string, error)
}

// New validates the required ports and freezes them. The reclaim seam is
// optional: a nil port fails closed at the use site for a storage order.
func New(deps Deps) (*T, error) {
	if deps.Orders == nil || deps.Shop == nil {
		return nil, internal.Invalid("payment: Deps.Orders and Shop are required")
	}
	if deps.Audit == nil {
		return nil, internal.Invalid("payment: Deps.Audit is required (an administrator write is always audited)")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("payment: Deps.Now and NewID are required")
	}
	return &T{
		orders:    deps.Orders,
		shop:      deps.Shop,
		reclaimer: deps.Reclaimer,
		reverser:  deps.Reverser,
		audit:     deps.Audit,
		now:       deps.Now,
		newID:     deps.NewID,
	}, nil
}

// RefundOrder reverses one fully paid order. See api.AdminWrite.RefundOrder for
// the contract: a refunded order replays as the original receipt, a failed
// reclaim or reversal leaves the order in refunding for a retry to resume, and
// an unreachable seam refuses the credits or storage order without changing
// state.
func (t *T) RefundOrder(ctx context.Context, actorUserID, orderID string, req api.RefundOrderRequest) (api.PaymentOrder, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return api.PaymentOrder{}, internal.Invalid("payment: order id is required")
	}
	reason := strings.TrimSpace(req.Reason)

	order, err := t.orders.FindByID(ctx, orderID)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if order.ID == "" {
		return api.PaymentOrder{}, internal.NotFound("payment: order %s does not exist", orderID)
	}

	switch order.Status {
	case api.OrderStatusRefunded:
		// Idempotent replay: already terminal. No second reclaim, no second audit,
		// no terminal write.
		return order, nil
	case api.OrderStatusRefunding:
		return t.resume(ctx, actor, order, reason)
	case internal.StatusPaid:
		return t.start(ctx, actor, order, reason)
	default:
		return api.PaymentOrder{}, fmt.Errorf("%w: order %s is %s and cannot be refunded",
			api.ErrIllegalTransition, order.ID, order.Status)
	}
}

// start begins the reversal of a paid order: classify the product branch, take
// the paid -> refunding CAS slot (one winner), run the branch ledger action,
// then close the order into refunded.
func (t *T) start(ctx context.Context, actor string, order api.PaymentOrder, reason string) (api.PaymentOrder, error) {
	product, err := t.productForRefund(ctx, order)
	if err != nil {
		return api.PaymentOrder{}, err
	}

	// Resolve the branch action and fail closed on a missing seam or an
	// unreachable credits amount before any state change, so the paid order
	// never moves to refunding behind an action that cannot run.
	var action func() error
	if internal.IsStorageKind(product.Kind) {
		if t.reclaimer == nil {
			return api.PaymentOrder{}, internal.Invalid("payment: storage order %s cannot be refunded until the storage reclaim port is wired", order.ID)
		}
		action = func() error { return t.reclaim(ctx, order, actor, reason) }
	} else {
		if err := t.creditsReversalAvailable(order, reason); err != nil {
			return api.PaymentOrder{}, err
		}
		action = func() error { return t.reverse(ctx, order, actor, reason) }
	}

	now := t.now().UTC()
	initiated := order
	initiated.Status = api.OrderStatusRefunding
	initiated.UpdatedAt = now
	entry, err := t.refundEntry(actor, order, api.OrderStatusRefunding, reason)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	stored, err := t.orders.AdvanceThen(ctx, initiated, internal.StatusPaid, t.auditThen(ctx, entry))
	if err != nil {
		return t.classifyTransition(ctx, err, order.ID)
	}

	if err := action(); err != nil {
		// The order stays refunding: a later retry resumes the reversal instead of
		// starting over.
		return api.PaymentOrder{}, err
	}
	return t.complete(ctx, actor, stored, reason)
}

// resume continues a reversal that stopped in refunding: the earlier attempt
// moved the order out of paid but did not finish the terminal write. Re-run the
// idempotent branch action, then close the order into refunded.
func (t *T) resume(ctx context.Context, actor string, order api.PaymentOrder, reason string) (api.PaymentOrder, error) {
	product, err := t.productForRefund(ctx, order)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if internal.IsStorageKind(product.Kind) {
		if t.reclaimer == nil {
			return api.PaymentOrder{}, internal.Invalid("payment: storage order %s cannot be refunded until the storage reclaim port is wired", order.ID)
		}
		if err := t.reclaim(ctx, order, actor, reason); err != nil {
			return api.PaymentOrder{}, err
		}
	} else {
		if err := t.reverse(ctx, order, actor, reason); err != nil {
			return api.PaymentOrder{}, err
		}
	}
	return t.complete(ctx, actor, order, reason)
}

// creditsReversalAvailable refuses a credits order whose reversal cannot run
// before the paid -> refunding CAS: the seam is unwired, the credited amount is
// zero (or negative), or the audit reason is missing. Billing rejects an empty
// reason on its side, so the refund front refuses it too rather than landing
// the order in refunding behind a ledger call that fails.
func (t *T) creditsReversalAvailable(order api.PaymentOrder, reason string) error {
	if t.reverser == nil {
		return internal.Invalid("payment: credits order %s cannot be refunded until the billing reversal port is wired", order.ID)
	}
	if order.CreditedMicrocredits <= 0 {
		return internal.Invalid("payment: credits order %s carries no credited microcredits and cannot be reversed", order.ID)
	}
	if strings.TrimSpace(reason) == "" {
		return internal.Invalid("payment: a refund reason is required to reverse a credits order %s", order.ID)
	}
	return nil
}

// reverse asks the billing seam to deduct back the whole credited microcredit
// value behind the order. The reference key "payment_reversal:<orderID>" makes
// the call idempotent: a resume replay finds the already reversed record and
// writes nothing a second time. The whole amount is reversed; no partial
// refund, no top-up adjustment, and no negative balance.
func (t *T) reverse(ctx context.Context, order api.PaymentOrder, actor, reason string) error {
	if err := t.creditsReversalAvailable(order, reason); err != nil {
		return err
	}
	entry := billingapi.ReversalEntry{
		UserID:             order.UserID,
		OrderID:            order.ID,
		ReferenceKey:       internal.ReferencePaymentReversal + order.ID,
		ActorUserID:        actor,
		Reason:             reason,
		Memo:               "payment reversal " + order.Provider + " " + order.ProviderOrderID,
		AmountMicrocredits: order.CreditedMicrocredits,
	}
	_, err := t.reverser.ReverseCredits(ctx, entry)
	if err != nil {
		// Keep the billing classification chain intact: an insufficient balance
		// or a reference-key conflict must not be swallowed into an invalid
		// request or a store-unavailable error.
		switch {
		case errors.Is(err, billingapi.ErrInsufficientCredits),
			errors.Is(err, billingapi.ErrReferenceKeyConflict),
			errors.Is(err, api.ErrInvalidRequest):
			return err
		}
		return internal.StoreError(err)
	}
	return nil
}

// complete closes a refunding order into the refunded terminal state, stamping
// the refunded facts and riding the completion audit entry on the same
// transaction.
func (t *T) complete(ctx context.Context, actor string, order api.PaymentOrder, reason string) (api.PaymentOrder, error) {
	now := t.now().UTC()
	finished := order
	finished.Status = api.OrderStatusRefunded
	finished.RefundedAt = now
	finished.RefundedBy = actor
	finished.RefundReason = reason
	finished.UpdatedAt = now
	entry, err := t.refundEntry(actor, order, api.OrderStatusRefunded, reason)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	stored, err := t.orders.AdvanceRefunded(ctx, finished, api.OrderStatusRefunding, t.auditThen(ctx, entry))
	if err != nil {
		return t.classifyTransition(ctx, err, order.ID)
	}
	return stored, nil
}

// productForRefund resolves the catalogue product behind the order so the branch
// can read its kind. A missing product is NotFound, so the refund cannot guess
// the entitlement branch.
func (t *T) productForRefund(ctx context.Context, order api.PaymentOrder) (api.Product, error) {
	product, err := t.shop.Product(ctx, order.ProductID)
	if err != nil {
		return api.Product{}, internal.StoreError(err)
	}
	if product.ID == "" {
		return api.Product{}, internal.NotFound("payment: product %s does not exist", order.ProductID)
	}
	return product, nil
}

// reclaim asks the storage seam to revoke the issued entitlement behind the
// order. The reference key "payment:<orderID>" mirrors the issuance key, so the
// provider-side revoke is idempotent: a resume replay finds the already revoked
// grant and writes nothing a second time.
func (t *T) reclaim(ctx context.Context, order api.PaymentOrder, actor, reason string) error {
	req := api.StorageGrantReclaimRequest{
		ReferenceKey: internal.ReferencePayment + order.ID,
		RevokedBy:    actor,
		Reason:       reason,
	}
	if err := t.reclaimer.RevokeStorageGrant(ctx, req); err != nil {
		if errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
			return err
		}
		return internal.StoreError(err)
	}
	return nil
}

// refundEntry builds the governance entry for one refund state change. The
// entry names the transition it rides on, so a rolled-back write leaves no audit
// row and a replay builds no entry at all.
func (t *T) refundEntry(actor string, order api.PaymentOrder, toStatus, reason string) (auditmodel.Entry, error) {
	extra := map[string]string{}
	if reason != "" {
		extra["reason"] = reason
	}
	return internal.AuditEntry(actor, internal.ActionAdminOrderRefund, internal.TargetTypeOrder, order.ID,
		fmt.Sprintf("admin refund order %s: %s -> %s", order.ID, order.Status, toStatus),
		internal.StatusMetadata(order.Status, toStatus, order.Provider, extra), t.now(), t.newID)
}

// auditThen wraps one governance entry into the transaction callback the store
// runs last inside the write that actually happened.
func (t *T) auditThen(ctx context.Context, entry auditmodel.Entry) func(tx.Tx) error {
	return func(txn tx.Tx) error { return t.audit.AppendTx(ctx, txn, entry) }
}

// classifyTransition maps a lost CAS race onto the current row: a concurrent
// refund may have already moved the order out of the expected state, in which
// case the caller observes the current row instead of a conflict. Any other
// persistence failure stays a classified store error.
func (t *T) classifyTransition(ctx context.Context, err error, orderID string) (api.PaymentOrder, error) {
	if !errors.Is(err, api.ErrIllegalTransition) {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	current, findErr := t.orders.FindByID(ctx, orderID)
	if findErr != nil || current.ID == "" {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	return current, nil
}
