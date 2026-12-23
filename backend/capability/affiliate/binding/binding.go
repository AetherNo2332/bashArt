// axis: affiliate.binding | root: T

// Package binding enforces the affiliate attribution invariant: one account binds
// to at most one promoter, repeating the same binding is idempotent, self-bind
// and a rebind to a different promoter are refused. It holds no persistence of
// its own; the profiles port is injected by the capability root.
package binding

import (
	"context"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/binding/internal"
)

// profiles is the binding subpackage's own narrow persistence port (api/deps.go
// ports are injected by assembly/ only, guard G3).
type profiles interface {
	Lookup(ctx context.Context, code string) (promoterUserID string, commissionBPS int64, err error)
	Bind(ctx context.Context, code, referredUserID string, at time.Time) (promoterUserID string, bound bool, err error)
	Binding(ctx context.Context, referredUserID string) (promoterUserID string, commissionBPS int64, err error)
}

// Deps is the binding dependency statement.
type Deps struct {
	Profiles profiles
	Now      func() time.Time
}

// T is the binding facade. All fields are immutable references, so every method
// is safe for concurrent use.
type T struct {
	profiles profiles
	now      func() time.Time
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Profiles == nil || deps.Now == nil {
		return nil, internal.Invalid("affiliate binding: Deps.Profiles and Deps.Now are required")
	}
	return &T{profiles: deps.Profiles, now: deps.Now}, nil
}

// Bind records the affiliate relationship of one referred user. The code is
// trimmed and lowercased before lookup; a user cannot bind their own code;
// repeating the same binding returns the original promoter; a second bind to a
// different promoter is refused.
func (t *T) Bind(ctx context.Context, req api.BindRequest) (string, error) {
	if err := internal.ValidateBind(req.Code, req.ReferredUserID); err != nil {
		return "", err
	}
	code := internal.NormalizeCode(req.Code)
	promoter, _, err := t.profiles.Lookup(ctx, code)
	if err != nil {
		return "", internal.StoreError(err)
	}
	if promoter == "" {
		return "", internal.NotFound("affiliate: code %s does not exist", req.Code)
	}
	if promoter == req.ReferredUserID {
		return "", internal.Invalid("affiliate: a user cannot bind their own affiliate code")
	}
	existing, _, err := t.profiles.Binding(ctx, req.ReferredUserID)
	if err != nil {
		return "", internal.StoreError(err)
	}
	if existing != "" {
		if existing == promoter {
			return existing, nil
		}
		return "", internal.Invalid("affiliate: user %s is already bound to a different promoter", req.ReferredUserID)
	}
	boundPromoter, bound, err := t.profiles.Bind(ctx, code, req.ReferredUserID, t.now().UTC())
	if err != nil {
		return "", internal.StoreError(err)
	}
	if boundPromoter == "" {
		return "", internal.NotFound("affiliate: code %s does not exist", req.Code)
	}
	if !bound {
		// A concurrent bind won the unique referred_user_id index. Same
		// promoter is the idempotent replay; a different one is a conflict.
		current, _, readErr := t.profiles.Binding(ctx, req.ReferredUserID)
		if readErr != nil {
			return "", internal.StoreError(readErr)
		}
		if current == boundPromoter {
			return current, nil
		}
		return "", internal.Invalid("affiliate: user %s is already bound to a different promoter", req.ReferredUserID)
	}
	return boundPromoter, nil
}

// Binding returns the promoter bound to referredUserID and that promoter's
// per-profile commission override (0 means use the policysettings rate).
func (t *T) Binding(ctx context.Context, referredUserID string) (string, int64, error) {
	if err := internal.ValidateBinding(referredUserID); err != nil {
		return "", 0, err
	}
	promoter, bps, err := t.profiles.Binding(ctx, referredUserID)
	if err != nil {
		return "", 0, internal.StoreError(err)
	}
	return promoter, bps, nil
}