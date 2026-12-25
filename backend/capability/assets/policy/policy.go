// axis: assets.policy | root: T

// Package policy enforces the assets runtime-policy invariant: resolving the
// object-storage transfer/URL/buffer/error-body limits and the recycle-bin
// retention window from one policy document, validating a document before it
// is saved, and falling back to the built-in default when no row is
// configured. Evaluation is pure; the persistence slice is injected by
// assembly, and the package never imports a sibling capability's
// implementation.
package policy

import (
	"context"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/policy/internal"
)

// Store is the persistence slice the facade needs. The adapter is assembled by
// assembly over the policysettings typed settings key; the interface is kept
// local so a sibling capability's contract type never crosses this boundary.
type Store interface {
	Load(ctx context.Context) (api.AssetsPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.AssetsPolicy, expectedRevision int64) (int64, error)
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
func DefaultPolicy() api.AssetsPolicy {
	return internal.DefaultPolicy()
}

// Policy reads the current policy document and its revision. A nil store, a
// store failure or an absent row returns the built-in default at revision 0 so
// the capability still serves a usable runtime caliber while policies are not
// injected.
func (t *T) Policy(ctx context.Context) (api.AssetsPolicy, int64, error) {
	if t.store == nil {
		return internal.DefaultPolicy(), 0, nil
	}
	doc, revision, err := t.store.Load(ctx)
	if err != nil {
		return internal.DefaultPolicy(), 0, nil
	}
	return internal.Normalize(doc), revision, nil
}

// SavePolicy validates the submitted document, normalizes it, then persists it
// under CAS. It returns the new revision. Validation runs before normalization
// so an out-of-range leaf cannot be silently filled in.
func (t *T) SavePolicy(ctx context.Context, actorID string, doc api.AssetsPolicy, expectedRevision int64) (int64, error) {
	if err := internal.Validate(doc); err != nil {
		return 0, err
	}
	normalized := internal.Normalize(doc)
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

// TransferTimeout resolves the object-storage transfer timeout.
func (t *T) TransferTimeout(policy api.AssetsPolicy) time.Duration {
	return internal.TransferTimeout(policy)
}

// AccessURLTTL resolves the browser signed-URL lifetime.
func (t *T) AccessURLTTL(policy api.AssetsPolicy) time.Duration {
	return internal.AccessURLTTL(policy)
}

// ProviderAccessURLTTL resolves the lifetime of URLs handed to external
// providers.
func (t *T) ProviderAccessURLTTL(policy api.AssetsPolicy) time.Duration {
	return internal.ProviderAccessURLTTL(policy)
}

// NonSeekableBufferBytes resolves the non-seekable upload buffer ceiling.
func (t *T) NonSeekableBufferBytes(policy api.AssetsPolicy) int64 {
	return internal.NonSeekableBufferBytes(policy)
}

// ErrorBodyBytes resolves the retained object-storage error body ceiling.
func (t *T) ErrorBodyBytes(policy api.AssetsPolicy) int64 {
	return internal.ErrorBodyBytes(policy)
}

// RecycleBinRetentionDays resolves the recycle-bin retention window in days.
// An explicit zero means "never clean up".
func (t *T) RecycleBinRetentionDays(policy api.AssetsPolicy) int {
	return internal.RecycleBinRetentionDays(policy)
}

// RecycleBinRetention translates the retention window into a duration.
func (t *T) RecycleBinRetention(policy api.AssetsPolicy) time.Duration {
	return internal.RecycleBinRetention(policy)
}
