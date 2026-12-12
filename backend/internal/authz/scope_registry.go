package authz

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/identity"
)

// ScopeRegistry is the fail-closed ScopeResolver registry. The zero value is
// usable and starts with no registered kinds, so every resolution denies until
// an explicit resolver is installed.
type ScopeRegistry struct {
	mu        sync.RWMutex
	now       func() time.Time
	resolvers map[ScopeKind]ScopeResolver
}

// NewScopeRegistry returns an empty registry using the system clock.
func NewScopeRegistry() *ScopeRegistry {
	return newScopeRegistry(time.Now)
}

func newScopeRegistry(now func() time.Time) *ScopeRegistry {
	if now == nil {
		now = time.Now
	}
	return &ScopeRegistry{now: now, resolvers: make(map[ScopeKind]ScopeResolver)}
}

// RegisterScope installs the only resolver for a scope kind. Empty kinds, nil
// resolvers, and duplicate registrations are rejected.
func (r *ScopeRegistry) RegisterScope(kind ScopeKind, resolver ScopeResolver) error {
	if r == nil {
		return ErrScopeRegistryUnavailable
	}
	if strings.TrimSpace(string(kind)) == "" {
		return ErrInvalidScope
	}
	if isNilScopeResolver(resolver) {
		return ErrInvalidScopeResolver
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.resolvers == nil {
		r.resolvers = make(map[ScopeKind]ScopeResolver)
	}
	if _, exists := r.resolvers[kind]; exists {
		return ErrScopeAlreadyRegistered
	}
	r.resolvers[kind] = resolver
	return nil
}

// Resolve validates the principal and scope, dispatches to the registered
// resolver, and revalidates the result. Unregistered kinds, resolver errors,
// panics, empty results, expired results, and capability escalation all deny.
func (r *ScopeRegistry) Resolve(ctx context.Context, principal identity.Principal, scope ScopeRef) (ResolvedScope, error) {
	if r == nil {
		return ResolvedScope{}, ErrScopeRegistryUnavailable
	}
	if ctx == nil {
		return ResolvedScope{}, ErrScopeContextRequired
	}
	if err := ctx.Err(); err != nil {
		return ResolvedScope{}, err
	}
	if strings.TrimSpace(principal.Subject()) == "" || !principal.Owner.Valid() {
		return ResolvedScope{}, ErrInvalidPrincipal
	}
	if !scope.Valid() {
		return ResolvedScope{}, ErrInvalidScope
	}
	r.mu.RLock()
	resolver := r.resolvers[scope.Kind]
	r.mu.RUnlock()
	if isNilScopeResolver(resolver) {
		return ResolvedScope{}, ErrScopeUnregistered
	}
	resolved, err := r.invoke(ctx, principal, scope, resolver)
	if err != nil {
		return ResolvedScope{}, wrapScopeResolverError(err)
	}
	if err := ValidateResolvedScope(principal, scope, resolved, r.currentTime()); err != nil {
		return ResolvedScope{}, err
	}
	resolved.Capabilities = resolved.Capabilities.Clone()
	if resolved.Grant != nil {
		grant := *resolved.Grant
		grant.Capabilities = grant.Capabilities.Clone()
		resolved.Grant = &grant
	}
	return resolved, nil
}

// ResolveSet resolves a bounded multi-owner scope. A resolver that does not
// implement ScopeSetResolver denies, so single-owner resolvers can never be
// silently reused for multi-owner queries.
func (r *ScopeRegistry) ResolveSet(ctx context.Context, principal identity.Principal, scope ScopeRef, limit int) (ResolvedScopeSet, error) {
	if r == nil {
		return ResolvedScopeSet{}, ErrScopeRegistryUnavailable
	}
	if ctx == nil {
		return ResolvedScopeSet{}, ErrScopeContextRequired
	}
	if err := ctx.Err(); err != nil {
		return ResolvedScopeSet{}, err
	}
	if strings.TrimSpace(principal.Subject()) == "" || !principal.Owner.Valid() {
		return ResolvedScopeSet{}, ErrInvalidPrincipal
	}
	if !scope.Valid() {
		return ResolvedScopeSet{}, ErrInvalidScope
	}
	if limit <= 0 || limit > MaxResolvedOwners {
		return ResolvedScopeSet{}, ErrInvalidScopeLimit
	}
	r.mu.RLock()
	resolver := r.resolvers[scope.Kind]
	r.mu.RUnlock()
	if isNilScopeResolver(resolver) {
		return ResolvedScopeSet{}, ErrScopeUnregistered
	}
	setResolver, ok := resolver.(ScopeSetResolver)
	if !ok || isNilScopeSetResolver(setResolver) {
		return ResolvedScopeSet{}, ErrInvalidScopeResolver
	}
	set, err := r.invokeSet(ctx, principal, scope, limit, setResolver)
	if err != nil {
		return ResolvedScopeSet{}, wrapScopeResolverError(err)
	}
	if err := ValidateResolvedScopeSet(principal, scope, set, r.currentTime(), limit); err != nil {
		return ResolvedScopeSet{}, err
	}
	cloned := ResolvedScopeSet{Scopes: make([]ResolvedScope, 0, len(set.Scopes))}
	for _, resolved := range set.Scopes {
		resolved.Capabilities = resolved.Capabilities.Clone()
		if resolved.Grant != nil {
			grant := *resolved.Grant
			grant.Capabilities = grant.Capabilities.Clone()
			resolved.Grant = &grant
		}
		cloned.Scopes = append(cloned.Scopes, resolved)
	}
	return cloned, nil
}

func (r *ScopeRegistry) invoke(ctx context.Context, principal identity.Principal, scope ScopeRef, resolver ScopeResolver) (resolved ResolvedScope, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			resolved = ResolvedScope{}
			err = ErrScopeResolverFailed
		}
	}()
	return resolver.Resolve(ctx, principal, scope)
}

func (r *ScopeRegistry) invokeSet(ctx context.Context, principal identity.Principal, scope ScopeRef, limit int, resolver ScopeSetResolver) (set ResolvedScopeSet, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			set = ResolvedScopeSet{}
			err = ErrScopeResolverFailed
		}
	}()
	return resolver.ResolveSet(ctx, principal, scope, limit)
}

func wrapScopeResolverError(err error) error {
	if errors.Is(err, ErrScopeResolverFailed) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrScopeResolverFailed, err)
}

func (r *ScopeRegistry) currentTime() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

func isNilScopeResolver(resolver ScopeResolver) bool {
	if resolver == nil {
		return true
	}
	return isNilInterface(resolver)
}

func isNilScopeSetResolver(resolver ScopeSetResolver) bool {
	if resolver == nil {
		return true
	}
	return isNilInterface(resolver)
}

func isNilInterface(value any) bool {
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
