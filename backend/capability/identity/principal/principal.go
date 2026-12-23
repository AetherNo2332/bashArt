// axis: identity.principal | root: Factory

// Package principal is the zero-port value subpackage of identity: it holds the
// vocabulary of an authorization subject (owner kind, actor kind, capability
// ladder) and the pure factory that mints one, capped by the account role.
//
// The facade file below is the whole exported surface — Deps, Factory, New, the
// three For* methods, the capability ladder and the user owner kind — which keeps
// the subpackage inside the G1 budget. Everything else (the actor kinds, the
// system owner kind, the active status and the default TTL) stays unexported: the
// only consumer of the actor vocabulary is the minter itself, and scopeauthz
// registers the actor kinds it accepts as its own fail-closed set.
package principal

import (
	"fmt"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/principal/internal"
	"bashart/backend/foundation/identity"
)

// The capability ladder, ranked read < write < manage < admin. It is the shared
// value vocabulary of the domain: the literals live once in foundation/identity
// so consuming domains can name the same capabilities without an api→api edge.
const (
	CapRead   = identity.CapRead
	CapWrite  = identity.CapWrite
	CapManage = identity.CapManage
	CapAdmin  = identity.CapAdmin
)

// OwnerKind is the only owning entity kind identity mints for accounts.
const OwnerKind = "user"

const (
	// defaultTTL is the hard lifetime cap of a minted principal: authorization
	// decisions are re-derived at most five minutes apart.
	defaultTTL = 5 * time.Minute
	// ownerSystem marks an internal job principal; TargetAuthorizer deliberately
	// does not register this kind, so system principals cannot reach targets.
	ownerSystem = "system"
	// statusActive is the only account status that may carry authority.
	statusActive = "active"

	// The four actor kinds. An actor kind authorizes nothing by being minted here:
	// scopeauthz keeps its own registered set.
	actorUser   = "user"
	actorAgent  = "agent"
	actorWorker = "worker"
	actorSystem = "system"
)

// Deps fixes the principal lifetime and the clock. There are no ports: minting a
// principal is a pure function of the account row.
type Deps struct {
	TTL time.Duration
	Now func() time.Time
}

// Factory mints api.Principal values. It is immutable after New and safe for
// concurrent use.
type Factory struct {
	ttl time.Duration
	now func() time.Time
}

// New validates the clock and the lifetime cap.
func New(deps Deps) (*Factory, error) {
	if deps.Now == nil {
		return nil, fmt.Errorf("%w: principal.Deps.Now is required", api.ErrInvalid)
	}
	ttl := deps.TTL
	if ttl == 0 {
		ttl = defaultTTL
	}
	if ttl < 0 || ttl > defaultTTL {
		return nil, fmt.Errorf("%w: principal TTL %s exceeds the %s cap", api.ErrInvalid, ttl, defaultTTL)
	}
	return &Factory{ttl: ttl, now: deps.Now}, nil
}

// ForUser mints the principal of an interactive account. The capability ladder
// is capped by the role: a user never receives manage/admin by assertion.
func (f *Factory) ForUser(user api.User) (api.Principal, error) {
	if err := internal.ActiveAccount(user); err != nil {
		return api.Principal{}, err
	}
	return f.mint(user, actorUser, OwnerKind, internal.Capabilities(user.Role)), nil
}

// ForWorker mints a worker principal acting for the account. Workers are capped
// at read+write regardless of the account role.
func (f *Factory) ForWorker(user api.User) (api.Principal, error) {
	if err := internal.ActiveAccount(user); err != nil {
		return api.Principal{}, err
	}
	return f.mint(user, actorWorker, OwnerKind, internal.WorkerCapabilities()), nil
}

// ForSystem mints a non-user principal for an internal job. Its owner kind is
// "system", so TargetAuthorizer (which only registers the user owner kind)
// refuses it for target access: system work must go through its own contract.
func (f *Factory) ForSystem(subject string) (api.Principal, error) {
	if subject == "" {
		return api.Principal{}, fmt.Errorf("%w: system principal needs a subject", api.ErrInvalid)
	}
	now := f.now().UTC()
	return api.Principal{
		UserID:       subject,
		OwnerKind:    ownerSystem,
		Actor:        actorSystem,
		Role:         "system",
		Status:       statusActive,
		Capabilities: internal.SystemCapabilities(),
		IssuedAt:     now,
		ExpiresAt:    now.Add(f.ttl),
	}, nil
}

func (f *Factory) mint(user api.User, actor, ownerKind string, caps []api.Capability) api.Principal {
	now := f.now().UTC()
	return api.Principal{
		UserID:       user.ID,
		OwnerKind:    ownerKind,
		Actor:        actor,
		Role:         user.Role,
		Status:       user.Status,
		Capabilities: caps,
		IssuedAt:     now,
		ExpiresAt:    now.Add(f.ttl),
	}
}
