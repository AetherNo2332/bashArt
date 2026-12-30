// axis: affiliate.policy | root: T

// Package policy enforces the signup / check-in bonus policy invariant: the
// persisted bonus amounts are validated before saving, normalized on read,
// and fall back to the built-in defaults when the store is absent or fails.
// Evaluation is pure; the persistence slice is injected by assembly.
package policy

import (
	"context"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/policy/internal"
)

// Store is the persistence slice the facade needs. The adapter is assembled by
// assembly over the policysettings catalogue; the interface is kept local so
// a sibling capability's contract type never crosses this boundary.
type Store interface {
	Load(ctx context.Context) (api.BonusPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.BonusPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps freezes the bonus policy invariant's external inputs. A nil Store
// serves the built-in default policy.
type Deps struct {
	Store Store
}

// T is the policy facade. It holds an immutable reference only; methods are
// safe for concurrent callers.
type T struct {
	store Store
}

// New builds the policy facade. A nil store is accepted: reads then fall back
// to the built-in default rather than failing closed.
func New(deps Deps) (*T, error) {
	return &T{store: deps.Store}, nil
}

// DefaultPolicy returns the built-in fail-safe policy document.
func DefaultPolicy() api.BonusPolicy {
	return internal.DefaultPolicy()
}

// Policy reads the current bonus policy. A nil store, or a store failure,
// returns the built-in default at revision 0 so a fresh account still receives
// the seeded default while the policy is not injected.
func (t *T) Policy(ctx context.Context) (api.BonusPolicy, error) {
	if t.store == nil {
		return internal.DefaultPolicy(), nil
	}
	policy, revision, err := t.store.Load(ctx)
	if err != nil {
		return internal.DefaultPolicy(), nil
	}
	out := internal.Normalize(policy)
	out.Revision = revision
	return out, nil
}

// SavePolicy validates the submitted document, normalizes it, then persists it
// under CAS. It returns the new revision. Validation runs before normalization
// so an out-of-range leaf cannot be silently filled in.
func (t *T) SavePolicy(ctx context.Context, actorID string, policy api.BonusPolicy, expectedRevision int64) (int64, error) {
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
