package canvas

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// KindCanvas is the registered target kind for canvas documents.
const KindCanvas = identity.ResourceKind("canvas")

var (
	ErrUnavailable       = errors.New("canvas adapter: repository is unavailable")
	ErrPrincipalRequired = errors.New("canvas adapter: principal, actor, and owner are required")
	ErrTargetForbidden   = errors.New("canvas adapter: canvas target is not owned by the principal")
	ErrAccountInactive   = errors.New("canvas adapter: canvas owner is not active")
	ErrCapabilityMissing = errors.New("canvas adapter: principal lacks the requested canvas capability")
)

// Repository is the narrow canvas-owner lookup surface used by the authorizer.
// It is implemented by *repository.Repository.
type Repository interface {
	CanvasProjectForUser(userID string, id string) (*model.CanvasProject, error)
	User(id string) (*model.User, error)
}

// AuthorizerOptions wires the canvas target authorizer.
type AuthorizerOptions struct {
	Repository Repository
	Now        func() time.Time
	TTL        time.Duration
}

// Authorizer is the fail-closed canvas TargetAuthorizer. A non-empty target
// must resolve to a canvas owned by the principal's owner, and the owner
// account must be active.
type Authorizer struct {
	repo Repository
	now  func() time.Time
	ttl  time.Duration
}

// NewAuthorizer validates its dependencies. A nil repository is a construction
// error so no canvas authorization can run half-wired.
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

// Authorize resolves the canvas target and mints a bounded grant.
func (a *Authorizer) Authorize(ctx context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
	if a == nil || a.repo == nil {
		return identity.Grant{}, ErrUnavailable
	}
	return a.authorize(ctx, a.repo, principal, capability, target)
}

// AuthorizeRepository runs the same decision against an explicit repository,
// so the canvas command service can authorize inside its write transaction.
func (a *Authorizer) AuthorizeRepository(ctx context.Context, repo Repository, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
	if a == nil {
		return identity.Grant{}, ErrUnavailable
	}
	if repo == nil {
		return identity.Grant{}, ErrUnavailable
	}
	return a.authorize(ctx, repo, principal, capability, target)
}

func (a *Authorizer) authorize(ctx context.Context, repo Repository, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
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
	if target.Kind != KindCanvas || strings.TrimSpace(target.ID) == "" {
		return identity.Grant{}, ErrTargetForbidden
	}
	project, err := repo.CanvasProjectForUser(owner.ID, target.ID)
	if err != nil || project == nil || project.UserID != owner.ID {
		return identity.Grant{}, ErrTargetForbidden
	}
	user, err := repo.User(owner.ID)
	if err != nil || user == nil || user.Status != model.UserStatusActive {
		return identity.Grant{}, ErrAccountInactive
	}
	capabilities := principalCanvasCapabilities(principal)
	if !capabilities.Has(capability) {
		return identity.Grant{}, ErrCapabilityMissing
	}
	now := a.now().UTC()
	epoch := project.Revision
	if epoch <= 0 {
		epoch = 1
	}
	return identity.Grant{
		ID:           kernel.NewID(),
		Subject:      principal.Subject(),
		Owner:        owner,
		Target:       target,
		Capabilities: capabilities,
		Epoch:        epoch,
		ExpiresAt:    now.Add(a.ttl),
	}, nil
}

// CommandAuthorizer adapts the canvas authorizer to
// commands.ServiceOptions.Authorize. An empty canvas ID is the create-canvas
// path: ownership cannot be resolved yet, so only an active owner is required.
func CommandAuthorizer(authorizer *Authorizer) func(context.Context, *repository.Repository, identity.Principal, string, string) error {
	return func(ctx context.Context, tx *repository.Repository, principal identity.Principal, canvasID, scope string) error {
		capability, ok := capabilityForScope(scope)
		if !ok {
			return ErrCapabilityMissing
		}
		owner := effectiveOwner(principal)
		if strings.TrimSpace(principal.Subject()) == "" || !owner.Valid() {
			return ErrPrincipalRequired
		}
		if !principalCanvasCapabilities(principal).Has(capability) {
			return ErrCapabilityMissing
		}
		if strings.TrimSpace(canvasID) == "" {
			user, err := tx.User(owner.ID)
			if err != nil || user == nil || user.Status != model.UserStatusActive {
				return ErrAccountInactive
			}
			return nil
		}
		_, err := authorizer.AuthorizeRepository(ctx, tx, principal, capability, identity.ResourceRef{Kind: KindCanvas, ID: canvasID})
		return err
	}
}

func capabilityForScope(scope string) (identity.Capability, bool) {
	switch scope {
	case "canvas.read":
		return identity.CapabilityRead, true
	case "canvas.write":
		return identity.CapabilityWrite, true
	default:
		return "", false
	}
}

func canvasCapabilities() identity.CapabilitySet {
	return identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite)
}

// principalCanvasCapabilities prefers the authz-minted capability snapshot.
// Legacy principals minted with OwnerScopes() have no capabilities yet, so
// their canvas.* scopes are mapped for the migration window only. ID-08 tracks
// deleting the scope fallback once every producer mints capabilities.
func principalCanvasCapabilities(principal identity.Principal) identity.CapabilitySet {
	if !principal.Capabilities.Empty() {
		return principal.Capabilities.Intersect(canvasCapabilities())
	}
	capabilities := make(identity.CapabilitySet, 0, 2)
	if principal.HasScope("canvas.read") {
		capabilities = append(capabilities, identity.CapabilityRead)
	}
	if principal.HasScope("canvas.write") {
		capabilities = append(capabilities, identity.CapabilityWrite)
	}
	return capabilities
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
