// axis: identity.scopeauthz | root: T

// Package scopeauthz enforces the single authorization decision of the capability:
// may this principal reach this target kind, this owner and this capability? It
// is fail-closed — every rule it cannot positively confirm is a denial — and it
// re-reads the account status before allowing anything.
package scopeauthz

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/scopeauthz/internal"
)

// Users is the ONE port surface of scopeauthz, and the only exported interface of
// this subpackage: the live account reader the decision re-checks before it
// allows anything. It is a local declaration of the same shape as api.Directory
// (G3), so assembly hands the api implementation straight in.
type Users interface {
	UserByID(ctx context.Context, userID string) (api.User, error)
}

// Deps fixes the registered target kinds, the decision lifetime and the account
// reader used for the live status check.
type Deps struct {
	// Kinds is the target-kind allowlist. An unregistered kind is always denied;
	// an empty allowlist therefore denies everything.
	Kinds []string
	// TTL caps how long a principal may stay authoritative (default 5m).
	TTL time.Duration
	Now func() time.Time
	// Users is the live account reader (the api.Directory implementation).
	Users Users
}

// T is the authorizer. It is immutable after New and safe for concurrent use.
type T struct {
	users     Users
	kinds     []string
	ttl       time.Duration
	now       func() time.Time
	maxOwners int
}

// New validates the ports and freezes the allowlist.
func New(deps Deps) (*T, error) {
	if deps.Users == nil {
		return nil, fmt.Errorf("%w: scopeauthz.Deps.Users is required", api.ErrInvalid)
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("%w: scopeauthz.Deps.Now is required", api.ErrInvalid)
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = DecisionTTL
	}
	if ttl > DecisionTTL {
		return nil, fmt.Errorf("%w: decision TTL %s exceeds %s", api.ErrInvalid, ttl, DecisionTTL)
	}
	kinds := make([]string, 0, len(deps.Kinds))
	seen := map[string]bool{}
	for _, kind := range deps.Kinds {
		kind = strings.TrimSpace(kind)
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		kinds = append(kinds, kind)
	}
	return &T{users: deps.Users, kinds: kinds, ttl: ttl, now: deps.Now, maxOwners: MaxResolvedOwners}, nil
}

// Authorize answers one access question. The pure rules decide first; only then
// is the account status re-read. A missing account stays the uniform
// unauthenticated refusal, while a persistence failure is reported as
// ErrUnavailable; neither authorizes.
func (t *T) Authorize(ctx context.Context, principal api.Principal, request api.AccessRequest) error {
	now := t.now().UTC()
	if err := internal.Decide(principal, request, internal.Config{
		Kinds:     t.kinds,
		MaxOwners: t.maxOwners,
		TTL:       t.ttl,
		Now:       now,
	}); err != nil {
		return err
	}
	user, err := t.users.UserByID(ctx, principal.UserID)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return fmt.Errorf("%w: account could not be verified", api.ErrUnauthenticated)
		}
		return fmt.Errorf("%w: account could not be verified", api.ErrUnavailable)
	}
	if user.Status != internal.StatusActive {
		return fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	return nil
}
