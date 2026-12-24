// axis: affiliate.commission | root: T

// Package commission enforces the affiliate commission invariant: floor(base * bps
// / 10000) microcredits, one commission row and one ledger credit per order
// reference, gated by the policysettings snapshot (enabled / mode / rate). The
// credit itself is written only through billing's public credit contract.
package commission

import (
	"context"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/commission/internal"
)

// bindings is the binding lookup seam (the binding facade satisfies it).
type bindings interface {
	Binding(ctx context.Context, referredUserID string) (promoterUserID string, commissionBPS int64, err error)
}

// recordStore persists the commission row.
type recordStore interface {
	Record(ctx context.Context, record api.CommissionRecord) (bool, error)
}

// ledger is the billing commission-credit port.
type ledger interface {
	CreditCommission(ctx context.Context, req api.CreditRequest) (api.CreditResult, error)
}

// policy supplies the affiliate policy snapshot.
type policy interface {
	AffiliateSettings(ctx context.Context) (api.Settings, error)
}

// promoters answers identity's is_promoter flag (assigned mode only).
type promoters interface {
	IsPromoter(ctx context.Context, userID string) (bool, error)
}

// Deps is the commission dependency statement.
type Deps struct {
	Bindings  bindings
	Store     recordStore
	Ledger    ledger
	Policy    policy
	Promoters promoters
	Now       func() time.Time
	NewID     func() (string, error)
}

// T is the commission facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	bindings  bindings
	store     recordStore
	ledger    ledger
	policy    policy
	promoters promoters
	now       func() time.Time
	newID     func() (string, error)
}

// New validates the ports and freezes them. Promoters may be nil: assigned mode
// then fails closed (no commission) instead of crediting an unverified promoter.
func New(deps Deps) (*T, error) {
	if deps.Bindings == nil || deps.Store == nil || deps.Ledger == nil || deps.Policy == nil {
		return nil, internal.Invalid("affiliate commission: Deps.Bindings, Deps.Store, Deps.Ledger and Deps.Policy are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("affiliate commission: Deps.Now and Deps.NewID are required")
	}
	return &T{
		bindings: deps.Bindings, store: deps.Store, ledger: deps.Ledger, policy: deps.Policy,
		promoters: deps.Promoters, now: deps.Now, newID: deps.NewID,
	}, nil
}

// Commission computes one commission with an explicit rate, records it once per
// order reference and credits it once through billing's credit contract.
func (t *T) Commission(ctx context.Context, req api.CommissionRequest) (api.CommissionAmount, error) {
	if err := internal.ValidateCommission(req); err != nil {
		return api.CommissionAmount{}, err
	}
	referenceKey := internal.Reference(req.OrderID)
	amount := api.CommissionAmount{ReferenceKey: referenceKey}
	value, err := internal.Commission(req.BaseMicrocredits, req.CommissionBPS)
	if err != nil {
		return api.CommissionAmount{}, err
	}
	amount.Microcredits.Set(&value)
	if value.Sign() <= 0 {
		return amount, nil
	}
	now := t.now().UTC()
	rowID, err := t.newID()
	if err != nil {
		return api.CommissionAmount{}, err
	}
	if _, err := t.store.Record(ctx, api.CommissionRecord{
		ID:                       rowID,
		ReferrerUserID:           req.ReferrerUserID,
		ReferredUserID:           req.ReferredUserID,
		OrderID:                  req.OrderID,
		OrderCreditsMicrocredits: req.BaseMicrocredits,
		RateBPS:                  req.CommissionBPS,
		AmountMicrocredits:       value,
		ReferenceKey:             referenceKey,
		CreatedAt:                now,
	}); err != nil {
		return api.CommissionAmount{}, internal.StoreError(err)
	}
	entryID, err := t.newID()
	if err != nil {
		return api.CommissionAmount{}, err
	}
	result, err := t.ledger.CreditCommission(ctx, api.CreditRequest{
		EntryID:            entryID,
		UserID:             req.ReferrerUserID,
		OrderID:            req.OrderID,
		ReferenceKey:       referenceKey,
		ActorUserID:        req.ReferredUserID,
		Memo:               "affiliate commission of " + req.OrderID,
		AmountMicrocredits: value,
		CreatedAt:          now,
	})
	if err != nil {
		return api.CommissionAmount{}, internal.StoreError(err)
	}
	amount.Applied = result.Applied
	return amount, nil
}

// CommissionForOrder resolves the binding of a paid user and credits the
// promoter's commission once for the order. It is the payment callback's entry
// into the affiliate rule: payment knows only this method and never the
// affiliate tables. A disabled policy, an unbound user, a self-binding row, a
// non-promoter in assigned mode or a zero rate is a no-op.
func (t *T) CommissionForOrder(ctx context.Context, req api.CommissionForOrderRequest) (api.CommissionAmount, error) {
	if err := internal.ValidateForOrder(req); err != nil {
		return api.CommissionAmount{}, err
	}
	if req.BaseMicrocredits.Sign() <= 0 {
		return api.CommissionAmount{}, nil
	}
	settings, err := t.policy.AffiliateSettings(ctx)
	if err != nil {
		return api.CommissionAmount{}, internal.StoreError(err)
	}
	if !settings.Enabled {
		return api.CommissionAmount{}, nil
	}
	promoter, bps, err := t.bindings.Binding(ctx, req.ReferredUserID)
	if err != nil {
		return api.CommissionAmount{}, internal.StoreError(err)
	}
	if promoter == "" || promoter == req.ReferredUserID {
		return api.CommissionAmount{}, nil
	}
	approved := true
	if settings.Mode == api.ModeAssigned {
		if t.promoters == nil {
			approved = false
		} else {
			approved, err = t.promoters.IsPromoter(ctx, promoter)
			if err != nil {
				return api.CommissionAmount{}, internal.StoreError(err)
			}
		}
	}
	if !internal.Eligible(settings, approved) {
		return api.CommissionAmount{}, nil
	}
	rate := bps
	if rate <= 0 {
		rate = settings.RateBPS
	}
	if rate <= 0 {
		return api.CommissionAmount{}, nil
	}
	return t.Commission(ctx, api.CommissionRequest{
		ReferrerUserID:   promoter,
		ReferredUserID:   req.ReferredUserID,
		OrderID:          req.OrderID,
		BaseMicrocredits: req.BaseMicrocredits,
		CommissionBPS:    rate,
	})
}

// Eligible forwards the shared eligibility predicate. It lets the capability
// root apply the same gate to the user-side read axes without a second copy of
// the rule.
func (t *T) Eligible(settings api.Settings, approved bool) bool {
	return internal.Eligible(settings, approved)
}