// axis: affiliate.profile | root: T

// Package profile enforces the promoter-profile invariant: one profile per
// eligible account, lazily created on first overview read, with a short
// lowercase code carried by the partial unique code index. A profile is never
// created for an account that fails the eligibility gate, and cancelling a
// promoter never deletes the profile or its history.
package profile

import (
	"context"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/profile/internal"
)

// profileLookup resolves an existing profile. It is the read subset of the
// profile seam, declared locally so the invariant can be faked in tests without
// naming a root port (G3).
type profileLookup interface {
	ProfileByUserID(ctx context.Context, userID string) (code string, commissionBPS int64, err error)
}

// profileWrite inserts a lazily-created profile. A code unique-index conflict
// surfaces as an error for the caller's retry loop.
type profileWrite interface {
	EnsureProfile(ctx context.Context, userID, code string, at time.Time) (bool, error)
}

// Deps is the profile invariant's complete dependency statement.
type Deps struct {
	Lookup  profileLookup
	Store   profileWrite
	Now     func() time.Time
	NewCode func() (string, error)
}

// T is the profile facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	lookup  profileLookup
	store   profileWrite
	now     func() time.Time
	newCode func() (string, error)
}

// New validates the ports and freezes them. The NewCode source may be nil: a
// missing source leaves code generation disabled and EnsureProfile fails closed
// when it first needs a code.
func New(deps Deps) (*T, error) {
	if deps.Lookup == nil || deps.Store == nil || deps.Now == nil {
		return nil, internal.Invalid("affiliate profile: Deps.Lookup, Deps.Store and Deps.Now are required")
	}
	return &T{lookup: deps.Lookup, store: deps.Store, now: deps.Now, newCode: deps.NewCode}, nil
}

// EnsureProfile returns the caller's promoter code, creating the profile on
// first read. A non-eligible account is left without a profile and returns the
// empty code; an existing profile is returned unchanged. A code conflict on the
// partial unique index retries up to api.MaxCodeRetries before failing.
func (t *T) EnsureProfile(ctx context.Context, userID string, eligible bool) (string, error) {
	if err := internal.ValidateUserID(userID); err != nil {
		return "", err
	}
	code, _, err := t.lookup.ProfileByUserID(ctx, userID)
	if err != nil {
		return "", internal.StoreError(err)
	}
	if code != "" {
		return code, nil
	}
	if !eligible {
		return "", nil
	}
	if t.newCode == nil {
		return "", internal.StoreError(api.ErrStoreUnavailable)
	}
	var lastErr error
	for attempt := 0; attempt < api.MaxCodeRetries; attempt++ {
		seed, err := t.newCode()
		if err != nil {
			return "", internal.StoreError(err)
		}
		candidate := internal.CodeFromSeed(seed)
		inserted, err := t.store.EnsureProfile(ctx, userID, candidate, t.now().UTC())
		if err != nil {
			lastErr = err
			continue
		}
		if inserted {
			return candidate, nil
		}
		// The profile appeared concurrently: re-read the winner's code.
		code, _, err := t.lookup.ProfileByUserID(ctx, userID)
		if err != nil {
			return "", internal.StoreError(err)
		}
		if code != "" {
			return code, nil
		}
	}
	if lastErr == nil {
		lastErr = api.ErrStoreUnavailable
	}
	return "", internal.StoreError(lastErr)
}
