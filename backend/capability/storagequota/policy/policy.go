// axis: storagequota.policy | root: T

// Package policy enforces the capacity-policy invariant: resolving one account's
// base capacity from the policy document, capping the effective capacity,
// translating the grace window, and validating a document before it is saved.
// Evaluation is pure; the persistence slice is injected by assembly, and the
// package never imports a sibling capability's implementation.
package policy

import (
	"context"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/policy/internal"
)

// Store is the persistence slice the facade needs. The adapter is assembled by
// assembly over the policysettings typed settings key; the interface is kept
// local so a sibling capability's contract type never crosses this boundary.
type Store interface {
	Load(ctx context.Context) (api.StorageQuotaPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.StorageQuotaPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps freezes the policy invariant's external inputs. A nil Store serves the
// built-in default policy; a nil PlanResolver resolves the empty plan code.
type Deps struct {
	Store        Store
	PlanResolver func(ctx context.Context, userID string) (string, error)
}

// T is the policy facade. It holds immutable references only; methods are safe
// for concurrent callers.
type T struct {
	store        Store
	planResolver func(context.Context, string) (string, error)
}

// New builds the policy facade. A nil store is accepted: reads then fall back
// to the built-in default rather than failing closed.
func New(deps Deps) (*T, error) {
	return &T{store: deps.Store, planResolver: deps.PlanResolver}, nil
}

// DefaultPolicy returns the built-in fail-safe policy document.
func DefaultPolicy() api.StorageQuotaPolicy {
	return internal.DefaultPolicy()
}

// Policy reads the current policy document and its revision. A nil store, or a
// store failure, returns the built-in default at revision 0 so a fresh account
// can still upload while policies are not injected.
func (t *T) Policy(ctx context.Context) (api.StorageQuotaPolicy, int64, error) {
	if t.store == nil {
		return internal.DefaultPolicy(), 0, nil
	}
	policy, revision, err := t.store.Load(ctx)
	if err != nil {
		return internal.DefaultPolicy(), 0, nil
	}
	return internal.Normalize(policy), revision, nil
}

// ResolveBase resolves one account's base capacity, its plan code and any
// per-user MaxBytes override. The resolution order is user override → plan
// tier → default base.
func (t *T) ResolveBase(ctx context.Context, userID string) (base int64, planCode string, maxOverride *int64, err error) {
	policy, _, err := t.Policy(ctx)
	if err != nil {
		return 0, "", nil, err
	}
	planCode = ""
	if t.planResolver != nil {
		planCode, err = t.planResolver(ctx, userID)
		if err != nil {
			return 0, "", nil, err
		}
	}
	base, maxOverride = internal.ResolveBase(policy, planCode, userID)
	return base, planCode, maxOverride, nil
}

// EffectiveLimit caps the effective capacity at the policy max and any per-user
// MaxBytes override.
func (t *T) EffectiveLimit(policy api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64 {
	return internal.EffectiveLimit(policy, base, granted, maxOverride)
}

// GracePeriod translates the configured grace window into a duration.
func (t *T) GracePeriod(policy api.StorageQuotaPolicy) time.Duration {
	return internal.GracePeriod(policy)
}

// SavePolicy validates the submitted document, normalizes it, then persists it
// under CAS. It returns the new revision. Validation runs before normalization
// so an out-of-range negative leaf cannot be silently filled in.
func (t *T) SavePolicy(ctx context.Context, actorID string, policy api.StorageQuotaPolicy, expectedRevision int64) (int64, error) {
	if err := internal.Validate(policy); err != nil {
		return 0, err
	}
	normalized := internal.Normalize(policy)
	if t.store == nil {
		return 0, api.ErrStoreUnavailable
	}
	return t.store.Save(ctx, actorID, normalized, expectedRevision)
}

// ResetPolicy restores the built-in default policy under CAS and returns the
// new revision.
func (t *T) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	if t.store == nil {
		return 0, api.ErrStoreUnavailable
	}
	return t.store.Reset(ctx, actorID, expectedRevision)
}
