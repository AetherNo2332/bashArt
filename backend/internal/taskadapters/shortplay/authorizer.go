package shortplay

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// KindShortplay is the registered target kind for shortplay works.
const KindShortplay = identity.ResourceKind("shortplay")

var (
	ErrUnavailable       = errors.New("shortplay adapter: repository is unavailable")
	ErrPrincipalRequired = errors.New("shortplay adapter: principal subject and owner are required")
	ErrTargetForbidden   = errors.New("shortplay adapter: shortplay target is not owned by the principal")
	ErrAccountInactive   = errors.New("shortplay adapter: shortplay owner is not active")
	ErrCapabilityMissing = errors.New("shortplay adapter: principal lacks the requested shortplay capability")
)

// Repository is the narrow shortplay-owner lookup surface used by the
// authorizer. It is implemented by *repository.Repository.
type Repository interface {
	ShortplayByID(id string) (*model.Shortplay, error)
	User(id string) (*model.User, error)
}

// AuthorizerOptions wires the shortplay target authorizer.
type AuthorizerOptions struct {
	Repository Repository
	Now        func() time.Time
	TTL        time.Duration
}

// Authorizer is the fail-closed shortplay TargetAuthorizer. A non-empty target
// must resolve to a work owned by the principal's owner, and the owner account
// must be active.
type Authorizer struct {
	repo Repository
	now  func() time.Time
	ttl  time.Duration
}

// NewAuthorizer validates its dependencies. A nil repository is a construction
// error so no shortplay authorization can run half-wired.
func NewAuthorizer(options AuthorizerOptions) (*Authorizer, error) {
	if options.Repository == nil {
		return nil, ErrUnavailable
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	ttl := options.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Authorizer{repo: options.Repository, now: now, ttl: ttl}, nil
}

// Authorize resolves the shortplay work and mints a bounded grant.
func (a *Authorizer) Authorize(ctx context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
	if a == nil || a.repo == nil {
		return identity.Grant{}, ErrUnavailable
	}
	if ctx == nil || ctx.Err() != nil {
		return identity.Grant{}, ErrTargetForbidden
	}
	owner := effectiveOwner(principal)
	if strings.TrimSpace(principal.Subject()) == "" || !owner.Valid() {
		return identity.Grant{}, ErrPrincipalRequired
	}
	if owner.Kind != identity.OwnerUser {
		return identity.Grant{}, ErrTargetForbidden
	}
	if strings.TrimSpace(string(capability)) == "" {
		return identity.Grant{}, ErrCapabilityMissing
	}
	if target.Kind != KindShortplay || strings.TrimSpace(target.ID) == "" {
		return identity.Grant{}, ErrTargetForbidden
	}
	row, err := a.repo.ShortplayByID(target.ID)
	if err != nil || row == nil || row.ID != target.ID || row.UserID != owner.ID {
		return identity.Grant{}, ErrTargetForbidden
	}
	user, err := a.repo.User(owner.ID)
	if err != nil || user == nil || user.Status != model.UserStatusActive {
		return identity.Grant{}, ErrAccountInactive
	}
	capabilities := principal.Capabilities.Intersect(shortplayCapabilities())
	if !capabilities.Has(capability) {
		return identity.Grant{}, ErrCapabilityMissing
	}
	return identity.Grant{
		ID:           kernel.NewID(),
		Subject:      principal.Subject(),
		Owner:        owner,
		Target:       target,
		Capabilities: capabilities,
		Epoch:        1,
		ExpiresAt:    a.currentTime().Add(a.ttl),
	}, nil
}

func (a *Authorizer) currentTime() time.Time {
	if a.now != nil {
		return a.now().UTC()
	}
	return time.Now().UTC()
}

func shortplayCapabilities() identity.CapabilitySet {
	return identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite)
}

// effectiveOwner tolerates legacy principals that only carry OwnerID. New code
// must mint Owner; the fallback is migration debt ID-08, not a new contract.
func effectiveOwner(principal identity.Principal) identity.OwnerScope {
	if principal.Owner.Valid() {
		return principal.Owner
	}
	if strings.TrimSpace(principal.OwnerID) == "" {
		return identity.OwnerScope{}
	}
	return identity.OwnerScope{Kind: identity.OwnerUser, ID: principal.OwnerID}
}

var _ authz.TargetAuthorizer = (*Authorizer)(nil)
