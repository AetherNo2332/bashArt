// axis: affiliate.bonus | root: T

// Package bonus enforces the signup and daily check-in bonus invariant. Every
// grant idempotently credits the billing ledger through the injected ledger
// port under a fixed reference key, and records the local grant row so the
// status view and the signup hook stay replay-safe. A disabled or zero-amount
// policy creates no ledger row and no grant row.
package bonus

import (
	"context"
	"math/big"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/bonus/internal"
)

// policyPort reads the current bonus policy snapshot.
type policyPort interface {
	Policy(ctx context.Context) (api.BonusPolicy, error)
}

// grantStore is the local bonus-grant record persistence slice, declared
// locally so the invariant can be faked without naming a root port (G3).
type grantStore interface {
	InsertGrant(ctx context.Context, record api.BonusGrantRecord) (bool, error)
	GrantRecordByType(ctx context.Context, userID, grantType string) (api.BonusGrantRecord, error)
	CheckinRecord(ctx context.Context, userID, day string) (api.BonusGrantRecord, error)
}

// ledgerPort credits one bonus grant into the billing ledger.
type ledgerPort interface {
	CreditBonus(ctx context.Context, req api.BonusCreditRequest) (api.CreditResult, error)
}

// Deps is the bonus invariant's complete dependency statement. The Ledger and
// Store slices may be nil: a nil slice disables the corresponding write axis
// rather than failing the whole capability.
type Deps struct {
	Policy  policyPort
	Store   grantStore
	Ledger  ledgerPort
	Now     func() time.Time
	NewID   func() (string, error)
}

// T is the bonus facade. All fields are immutable references; methods are safe
// for concurrent callers.
type T struct {
	policy policyPort
	store  grantStore
	ledger ledgerPort
	now    func() time.Time
	newID  func() (string, error)
}

// New validates the required ports and freezes the references.
func New(deps Deps) (*T, error) {
	if deps.Policy == nil || deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("affiliate bonus: Deps.Policy, Deps.Now and Deps.NewID are required")
	}
	return &T{policy: deps.Policy, store: deps.Store, ledger: deps.Ledger, now: deps.Now, newID: deps.NewID}, nil
}

// OnRegistered is the identity signup hook seam. It credits the one-time
// signup bonus when the policy amount is positive. The call is idempotent: a
// replay finds the local grant (or the ledger reference) and applies nothing
// again. A failure returns to the caller so the hook can retry; it never
// blocks registration on the marketing axis.
func (t *T) OnRegistered(ctx context.Context, userID string) error {
	if err := internal.ValidateUserID(userID); err != nil {
		return err
	}
	policy, err := t.policy.Policy(ctx)
	if err != nil {
		return internal.StoreError(err)
	}
	amount := policy.SignupBonusMicrocredits
	if amount <= 0 {
		return nil
	}
	if t.store != nil {
		existing, err := t.store.GrantRecordByType(ctx, userID, api.GrantTypeSignup)
		if err != nil {
			return internal.StoreError(err)
		}
		if existing.ID != "" {
			return nil
		}
	}
	if t.ledger == nil || t.store == nil {
		return nil
	}
	now := t.now().UTC()
	entryID, err := t.newID()
	if err != nil {
		return internal.StoreError(err)
	}
	reference := internal.SignupReferenceKey(userID)
	if _, err := t.ledger.CreditBonus(ctx, api.BonusCreditRequest{
		EntryID:            entryID,
		UserID:             userID,
		ReferenceKey:       reference,
		ActorUserID:        userID,
		Memo:               "affiliate signup bonus",
		AmountMicrocredits: *big.NewInt(amount),
		CreatedAt:          now,
	}); err != nil {
		return internal.StoreError(err)
	}
	_, err = t.store.InsertGrant(ctx, api.BonusGrantRecord{
		ID:                 entryID,
		UserID:             userID,
		GrantType:          api.GrantTypeSignup,
		GrantDay:           internal.Day(now),
		ReferenceKey:       reference,
		AmountMicrocredits: *big.NewInt(amount),
		CreatedAt:          now,
	})
	return internal.StoreError(err)
}

// Checkin applies today's check-in bonus. The same-day repeat returns the
// already-claimed state without crediting a second time. A zero-amount or
// disabled check-in returns Granted=false and writes no record.
func (t *T) Checkin(ctx context.Context, userID string) (api.CheckinGrant, error) {
	if err := internal.ValidateUserID(userID); err != nil {
		return api.CheckinGrant{}, err
	}
	day := internal.Day(t.now())
	if t.store != nil {
		existing, err := t.store.CheckinRecord(ctx, userID, day)
		if err != nil {
			return api.CheckinGrant{}, internal.StoreError(err)
		}
		if existing.ID != "" {
			return api.CheckinGrant{
				Granted:            false,
				AlreadyClaimed:     true,
				AmountMicrocredits: existing.AmountMicrocredits,
				CheckinDate:        day,
			}, nil
		}
	}
	policy, err := t.policy.Policy(ctx)
	if err != nil {
		return api.CheckinGrant{}, internal.StoreError(err)
	}
	amount := policy.CheckinBonusMicrocredits
	if amount <= 0 || t.ledger == nil || t.store == nil {
		return api.CheckinGrant{Granted: false, CheckinDate: day}, nil
	}
	now := t.now().UTC()
	entryID, err := t.newID()
	if err != nil {
		return api.CheckinGrant{}, internal.StoreError(err)
	}
	reference := internal.CheckinReferenceKey(userID, day)
	if _, err := t.ledger.CreditBonus(ctx, api.BonusCreditRequest{
		EntryID:            entryID,
		UserID:             userID,
		ReferenceKey:       reference,
		ActorUserID:        userID,
		Memo:               "affiliate daily check-in bonus",
		AmountMicrocredits: *big.NewInt(amount),
		CreatedAt:          now,
	}); err != nil {
		return api.CheckinGrant{}, internal.StoreError(err)
	}
	if _, err := t.store.InsertGrant(ctx, api.BonusGrantRecord{
		ID:                 entryID,
		UserID:             userID,
		GrantType:          api.GrantTypeCheckin,
		GrantDay:           day,
		ReferenceKey:       reference,
		AmountMicrocredits: *big.NewInt(amount),
		CreatedAt:          now,
	}); err != nil {
		return api.CheckinGrant{}, internal.StoreError(err)
	}
	return api.CheckinGrant{
		Granted:            true,
		AmountMicrocredits: *big.NewInt(amount),
		CheckinDate:       day,
	}, nil
}

// BonusStatus reports which grants have landed and the current policy amounts.
// Missing local records read as zero-value states; no missing projection is
// turned into a fabricated grant.
func (t *T) BonusStatus(ctx context.Context, userID string) (api.BonusStatus, error) {
	if err := internal.ValidateUserID(userID); err != nil {
		return api.BonusStatus{}, err
	}
	policy, err := t.policy.Policy(ctx)
	if err != nil {
		return api.BonusStatus{}, internal.StoreError(err)
	}
	status := api.BonusStatus{
		SignupBonusMicrocredits:  policy.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits,
	}
	if t.store == nil {
		return status, nil
	}
	day := internal.Day(t.now())
	if signup, err := t.store.GrantRecordByType(ctx, userID, api.GrantTypeSignup); err != nil {
		return api.BonusStatus{}, internal.StoreError(err)
	} else {
		status.SignupGranted = signup.ID != ""
	}
	if checkin, err := t.store.CheckinRecord(ctx, userID, day); err != nil {
		return api.BonusStatus{}, internal.StoreError(err)
	} else {
		status.CheckinToday = checkin.ID != ""
	}
	if ever, err := t.store.GrantRecordByType(ctx, userID, api.GrantTypeCheckin); err != nil {
		return api.BonusStatus{}, internal.StoreError(err)
	} else {
		status.CheckinClaimed = ever.ID != ""
	}
	return status, nil
}
