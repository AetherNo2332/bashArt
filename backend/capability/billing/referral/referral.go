// Package referral owns the referral binding and the commission credit. A
// commission is recorded once per order and written to the same ledger as every
// other credit, under the referral_commission entry type.
package referral

import (
	"context"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/referral/internal"
)

// profiles is the referral persistence port.
type profiles interface {
	Lookup(ctx context.Context, code string) (referrerUserID string, commissionBPS int64, err error)
	Bind(ctx context.Context, code, referredUserID string, at time.Time) (referrerUserID string, bound bool, err error)
	Binding(ctx context.Context, referredUserID string) (referrerUserID string, commissionBPS int64, err error)
	Record(ctx context.Context, commission api.CommissionRequest) (bool, error)
}

// ledger is the balance-movement port.
type ledger interface {
	Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error)
}

// Deps is the referral's own dependency statement.
type Deps struct {
	Profiles profiles
	Ledger   ledger
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the referral facade.
type T struct {
	profiles profiles
	ledger   ledger
	now      func() time.Time
	newID    func() (string, error)
}

// BindRequest binds one referred user to a referral code.
type BindRequest struct {
	Code           string
	ReferredUserID string
}

// CommissionRequest records and credits one commission.
type CommissionRequest struct {
	ReferrerUserID   string
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits big.Int
	CommissionBPS    int64
}

// Amount is the commission that was computed and (idempotently) credited.
type Amount struct {
	Microcredits big.Int
	ReferenceKey string
	Applied      bool
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Profiles == nil || deps.Ledger == nil {
		return nil, internal.Invalid("referral: Deps.Profiles and Deps.Ledger are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("referral: Deps.Now and Deps.NewID are required")
	}
	return &T{profiles: deps.Profiles, ledger: deps.Ledger, now: deps.Now, newID: deps.NewID}, nil
}

// Bind records the referral relationship. A user cannot bind their own code;
// repeating the same binding is idempotent and returns the original referrer,
// while a second bind to a different referrer is refused.
func (t *T) Bind(ctx context.Context, req BindRequest) (string, error) {
	if err := internal.ValidateBind(req.Code, req.ReferredUserID); err != nil {
		return "", err
	}
	code := internal.NormalizeCode(req.Code)
	referrer, _, err := t.profiles.Lookup(ctx, code)
	if err != nil {
		return "", internal.StoreError(err)
	}
	if referrer == "" {
		return "", internal.NotFound("referral: code %s does not exist", req.Code)
	}
	if referrer == req.ReferredUserID {
		return "", internal.Invalid("referral: a user cannot bind their own referral code")
	}
	existing, _, err := t.profiles.Binding(ctx, req.ReferredUserID)
	if err != nil {
		return "", internal.StoreError(err)
	}
	if existing != "" {
		if existing == referrer {
			return existing, nil
		}
		return "", internal.Invalid("referral: user %s is already bound to a different referrer", req.ReferredUserID)
	}
	boundReferrer, bound, err := t.profiles.Bind(ctx, code, req.ReferredUserID, t.now().UTC())
	if err != nil {
		return "", internal.StoreError(err)
	}
	if boundReferrer == "" {
		return "", internal.NotFound("referral: code %s does not exist", req.Code)
	}
	if !bound {
		// A concurrent bind won the unique referred_user_id index. Same
		// referrer is the idempotent replay; a different one is a conflict.
		current, _, readErr := t.profiles.Binding(ctx, req.ReferredUserID)
		if readErr != nil {
			return "", internal.StoreError(readErr)
		}
		if current == boundReferrer {
			return current, nil
		}
		return "", internal.Invalid("referral: user %s is already bound to a different referrer", req.ReferredUserID)
	}
	return boundReferrer, nil
}

// Commission computes the commission of one order and credits it once, through
// the shared ledger landing point.
func (t *T) Commission(ctx context.Context, req CommissionRequest) (Amount, error) {
	if err := internal.ValidateCommission(req.ReferrerUserID, req.ReferredUserID, req.OrderID, req.BaseMicrocredits, req.CommissionBPS); err != nil {
		return Amount{}, err
	}
	referenceKey := internal.Reference(req.OrderID)
	commission := api.CommissionRequest{
		ReferrerUserID:   req.ReferrerUserID,
		ReferredUserID:   req.ReferredUserID,
		OrderID:          req.OrderID,
		BaseMicrocredits: req.BaseMicrocredits,
		ReferenceKey:     referenceKey,
	}
	value, err := internal.Commission(req.BaseMicrocredits, req.CommissionBPS)
	if err != nil {
		return Amount{}, err
	}
	amount := Amount{ReferenceKey: referenceKey}
	amount.Microcredits.Set(&value)
	if value.Sign() <= 0 {
		return amount, nil
	}
	if _, err := t.profiles.Record(ctx, commission); err != nil {
		return Amount{}, internal.StoreError(err)
	}
	id, err := t.newID()
	if err != nil {
		return Amount{}, err
	}
	entry := api.LedgerEntry{
		ID:           id,
		UserID:       req.ReferrerUserID,
		EntryType:    internal.EntryReferralCommission,
		ReferenceKey: referenceKey,
		OrderID:      req.OrderID,
		ActorUserID:  req.ReferredUserID,
		Memo:         "referral commission of " + req.OrderID,
		CreatedAt:    t.now().UTC(),
	}
	entry.AmountMicrocredits = value
	zero := big.Int{}
	if _, applied, err := t.ledger.Apply(ctx, entry, value, zero); err != nil {
		return Amount{}, internal.StoreError(err)
	} else {
		amount.Applied = applied
	}
	return amount, nil
}

// CommissionForOrder resolves the referral binding of a paid user and credits
// the referrer's commission once for the order. It is the payment callback's
// entry into the referral rule: payment knows only this method, never the
// binding tables, and the commission arithmetic stays in this package. An
// unbound user, a self-binding row or a zero rate is a no-op.
func (t *T) CommissionForOrder(ctx context.Context, orderID, referredUserID string, baseMicrocredits big.Int) error {
	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(referredUserID) == "" {
		return internal.Invalid("referral: order_id and referred_user_id are required")
	}
	if baseMicrocredits.Sign() <= 0 {
		return nil
	}
	referrer, bps, err := t.profiles.Binding(ctx, referredUserID)
	if err != nil {
		return internal.StoreError(err)
	}
	if referrer == "" || referrer == referredUserID || bps == 0 {
		return nil
	}
	_, err = t.Commission(ctx, CommissionRequest{
		ReferrerUserID:   referrer,
		ReferredUserID:   referredUserID,
		OrderID:          orderID,
		BaseMicrocredits: baseMicrocredits,
		CommissionBPS:    bps,
	})
	return err
}
