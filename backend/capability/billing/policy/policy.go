// Package policy owns the credit-policy invariant: built-in defaults,
// read-side normalization and fail-closed write validation for signup and
// daily check-in bonuses. Evaluation is pure; the persistence slice is
// injected by assembly, and the package never imports database/sql or a
// sibling capability's implementation.
package policy

import (
	"context"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/policy/internal"
)

// CreditPolicyStore is the persistence slice the facade needs. The adapter is
// assembled by assembly over the policysettings typed settings key; the
// interface is kept local so a sibling capability's contract type never crosses
// this boundary (guard G3).
type CreditPolicyStore interface {
	Load(ctx context.Context) (api.CreditPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.CreditPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps freezes the policy invariant's external inputs. A nil Store serves the
// built-in safe default (0/0, Enabled=true, DailyCheckinEnabled=false).
type Deps struct {
	Store CreditPolicyStore
}

// T is the credit-policy facade. It holds immutable references only; methods
// are safe for concurrent callers.
type T struct {
	store CreditPolicyStore
}

// New builds the credit-policy facade. A nil store is accepted so existing
// callers keep working with the built-in zero-bonus default on reads.
func New(deps Deps) (*T, error) {
	return &T{store: deps.Store}, nil
}

// DefaultPolicy returns the built-in fail-safe policy document.
func DefaultPolicy() api.CreditPolicy {
	return internal.DefaultPolicy()
}

// CreditPolicy reads the current policy document and its revision. A nil
// store, or a store load failure, returns the built-in safe default (0/0) at
// revision 0 so no bonus is accidentally minted while policies are unavailable.
func (t *T) CreditPolicy(ctx context.Context) (api.CreditPolicy, int64, error) {
	if t.store == nil {
		return internal.DefaultPolicy(), 0, nil
	}
	policy, revision, err := t.store.Load(ctx)
	if err != nil {
		return internal.DefaultPolicy(), 0, nil
	}
	return internal.Normalize(policy), revision, nil
}

// SaveCreditPolicy validates the submitted document, normalizes it, then
// persists it under CAS. It returns the new revision. Validation runs before
// normalization so a negative amount fails closed with api.ErrInvalidRequest
// instead of being silently clamped to zero.
func (t *T) SaveCreditPolicy(ctx context.Context, actorID string, policy api.CreditPolicy, expectedRevision int64) (int64, error) {
	if err := internal.Validate(policy); err != nil {
		return 0, err
	}
	normalized := internal.Normalize(policy)
	if t.store == nil {
		return 0, api.ErrStoreUnavailable
	}
	return t.store.Save(ctx, actorID, normalized, expectedRevision)
}

// ResetCreditPolicy restores the built-in default policy under CAS and returns
// the new revision.
func (t *T) ResetCreditPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	if t.store == nil {
		return 0, api.ErrStoreUnavailable
	}
	return t.store.Reset(ctx, actorID, expectedRevision)
}
