// axis: identity.policy | root: T

// Package policy enforces the identity rate-limit policy invariant: resolving
// the four authentication throttle limits from the policy document, falling
// back to the legacy defaults when the row is absent or unreadable, and
// validating a document before it is saved. Evaluation is pure; the
// persistence slice is injected by assembly, and the package never imports a
// sibling capability's implementation.
package policy

import (
	"context"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/policy/internal"
)

// Store is the persistence slice the facade needs. The adapter is assembled by
// assembly over the policysettings typed settings key; the interface is kept
// local so a sibling capability's contract type never crosses this boundary.
type Store interface {
	Load(ctx context.Context) (api.IdentityPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.IdentityPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps freezes the policy invariant's external inputs. A nil Store serves the
// built-in default policy.
type Deps struct {
	Store Store
}

// T is the policy facade. It holds immutable references only; methods are safe
// for concurrent callers.
type T struct {
	store Store
}

// New builds the policy facade. A nil store is accepted: reads then fall back
// to the built-in default rather than failing closed.
func New(deps Deps) (*T, error) {
	return &T{store: deps.Store}, nil
}

// DefaultPolicy returns the built-in fail-safe policy document.
func DefaultPolicy() api.IdentityPolicy {
	return internal.DefaultPolicy()
}

// Policy reads the current policy document and its revision. A nil store, or a
// store failure, returns the built-in default at revision 0 so authentication
// stays available while policies are not injected. Zero/negative leaves are
// filled from the built-in defaults.
func (t *T) Policy(ctx context.Context) (api.IdentityPolicy, int64, error) {
	if t.store == nil {
		return internal.DefaultPolicy(), 0, nil
	}
	policy, revision, err := t.store.Load(ctx)
	if err != nil {
		return internal.DefaultPolicy(), 0, nil
	}
	return internal.Normalize(policy), revision, nil
}

// SavePolicy validates the submitted document, normalizes it, then persists it
// under CAS. It returns the new revision. Validation runs before normalization
// so an out-of-range leaf cannot be silently filled in.
func (t *T) SavePolicy(ctx context.Context, actorID string, policy api.IdentityPolicy, expectedRevision int64) (int64, error) {
	if err := internal.Validate(policy); err != nil {
		return 0, err
	}
	normalized := internal.Normalize(policy)
	if t.store == nil {
		return 0, api.ErrUnavailable
	}
	return t.store.Save(ctx, actorID, normalized, expectedRevision)
}

// ResetPolicy restores the built-in default policy under CAS and returns the
// new revision.
func (t *T) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	if t.store == nil {
		return 0, api.ErrUnavailable
	}
	return t.store.Reset(ctx, actorID, expectedRevision)
}
