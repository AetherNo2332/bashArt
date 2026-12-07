package authz

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/identity"
)

// Registry is the fail-closed TargetRegistry implementation. The zero value is
// usable and starts with no registered targets.
type Registry struct {
	mu      sync.RWMutex
	now     func() time.Time
	targets map[identity.ResourceKind]TargetAuthorizer
}

// NewRegistry returns an empty registry using the system clock.
func NewRegistry() *Registry {
	return &Registry{
		now:     time.Now,
		targets: make(map[identity.ResourceKind]TargetAuthorizer),
	}
}

// RegisterTarget registers the only authorizer for a target kind. Empty kinds,
// nil authorizers, and duplicate registrations are rejected.
func (r *Registry) RegisterTarget(kind identity.ResourceKind, authorizer TargetAuthorizer) error {
	if r == nil {
		return ErrRegistryUnavailable
	}
	if strings.TrimSpace(string(kind)) == "" {
		return ErrInvalidTarget
	}
	if isNilAuthorizer(authorizer) {
		return ErrInvalidAuthorizer
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.targets == nil {
		r.targets = make(map[identity.ResourceKind]TargetAuthorizer)
	}
	if _, exists := r.targets[kind]; exists {
		return ErrTargetAlreadyRegistered
	}
	r.targets[kind] = authorizer
	return nil
}

// Authorize resolves the target kind and validates the returned grant. Empty
// principals or owners, unregistered kinds, expired grants, and grants that do
// not match the subject, owner, target, or capability are all denied.
func (r *Registry) Authorize(ctx context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error) {
	if r == nil {
		return identity.Grant{}, ErrRegistryUnavailable
	}
	if strings.TrimSpace(principal.Subject()) == "" {
		return identity.Grant{}, ErrInvalidPrincipal
	}
	if !principal.Owner.Valid() {
		return identity.Grant{}, ErrInvalidOwner
	}
	if strings.TrimSpace(string(capability)) == "" {
		return identity.Grant{}, ErrInvalidCapability
	}
	if !target.Valid() {
		return identity.Grant{}, ErrInvalidTarget
	}
	r.mu.RLock()
	authorizer := r.targets[target.Kind]
	r.mu.RUnlock()
	if isNilAuthorizer(authorizer) {
		return identity.Grant{}, ErrTargetUnregistered
	}
	grant, err := authorizer.Authorize(ctx, principal, capability, target)
	if err != nil {
		return identity.Grant{}, fmt.Errorf("authz: target authorizer failed: %w", err)
	}
	if err := ValidateGrant(grant, r.currentTime()); err != nil {
		return identity.Grant{}, err
	}
	if grant.Subject != principal.Subject() {
		return identity.Grant{}, ErrGrantSubjectMismatch
	}
	if grant.Owner != principal.Owner {
		return identity.Grant{}, ErrGrantOwnerMismatch
	}
	if grant.Target != target {
		return identity.Grant{}, ErrGrantTargetMismatch
	}
	if !capabilitiesWithin(grant.Capabilities, principal.Capabilities) {
		return identity.Grant{}, ErrGrantCapabilityEscalation
	}
	if !grant.Capabilities.Has(capability) {
		return identity.Grant{}, ErrGrantCapabilityMissing
	}
	grant.Capabilities = grant.Capabilities.Clone()
	return grant, nil
}

func (r *Registry) currentTime() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

func capabilitiesWithin(granted, allowed identity.CapabilitySet) bool {
	for _, capability := range granted {
		if !allowed.Has(capability) {
			return false
		}
	}
	return true
}

func isNilAuthorizer(authorizer TargetAuthorizer) bool {
	if authorizer == nil {
		return true
	}
	value := reflect.ValueOf(authorizer)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
