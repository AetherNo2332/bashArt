package taskcenter

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

var (
	ErrUnavailable           = errors.New("task center: query adapter is unavailable")
	ErrPrincipalRequired     = errors.New("task center: authz-minted principal, owner, and actor are required")
	ErrResultLimitExceeded   = errors.New("task center: aggregated result exceeds the hard limit")
	ErrAggregationIncomplete = errors.New("task center: multi-owner result is truncated and cannot be reported as complete")
	ErrCursorUnsupported     = errors.New("task center: multi-owner aggregation does not support a single cursor")
)

const (
	defaultMaxTotal = 100
	hardMaxTotal    = 500
	// maxControlPageLimit mirrors the largest page the current task control
	// plane returns; larger limits are silently defaulted there.
	maxControlPageLimit = 100
)

// Item is one task view plus the resolved owner that produced it. The owner
// label is the aggregation source and must not be inferred from the view.
type Item struct {
	View  task.View
	Owner identity.OwnerScope
}

// Result is one bounded task-center page. NextCursor is only meaningful for a
// single-owner query; multi-owner aggregation rejects cursor input.
type Result struct {
	Items      []Item
	NextCursor string
}

// Options wires the query adapter. Every dependency is mandatory; a nil
// control plane, scope registry, or clock fails construction.
type Options struct {
	ControlPlane task.ControlPlane
	Scopes       *authz.ScopeRegistry
	Now          func() time.Time
	MaxTotal     int
}

// QueryAdapter is the bounded, fail-closed task-center query surface.
type QueryAdapter struct {
	control  task.ControlPlane
	scopes   *authz.ScopeRegistry
	now      func() time.Time
	maxTotal int
}

// NewQueryAdapter validates every dependency. MaxTotal defaults to 100 and may
// not exceed 500.
func NewQueryAdapter(options Options) (*QueryAdapter, error) {
	if options.ControlPlane == nil || options.Scopes == nil || options.Now == nil {
		return nil, ErrUnavailable
	}
	maxTotal := options.MaxTotal
	if maxTotal == 0 {
		maxTotal = defaultMaxTotal
	}
	if maxTotal < 0 || maxTotal > hardMaxTotal {
		return nil, ErrResultLimitExceeded
	}
	return &QueryAdapter{
		control:  options.ControlPlane,
		scopes:   options.Scopes,
		now:      options.Now,
		maxTotal: maxTotal,
	}, nil
}

// List returns tasks visible through the caller's own owner plus any explicitly
// resolved scopes. An empty scope list queries only the caller's owner.
func (a *QueryAdapter) List(ctx context.Context, principal identity.Principal, scopes []authz.ScopeRef, filter task.Filter) (Result, error) {
	if err := a.ready(ctx, principal); err != nil {
		return Result{}, err
	}
	if len(scopes) == 0 {
		return a.listOwn(ctx, principal, filter)
	}
	owners, err := a.resolveOwners(ctx, principal, scopes)
	if err != nil {
		return Result{}, err
	}
	if len(owners) == 1 {
		return a.listSingle(ctx, principal, owners[0], filter)
	}
	return a.listAggregated(ctx, principal, owners, filter)
}

// Get reads one task inside the principal's own owner scope. It deliberately
// accepts no scope list; cross-owner reads fail in task.ControlPlane.
func (a *QueryAdapter) Get(ctx context.Context, principal identity.Principal, id task.TaskID) (task.View, error) {
	if err := a.ready(ctx, principal); err != nil {
		return task.View{}, err
	}
	return a.control.Get(ctx, principal, id)
}

func (a *QueryAdapter) listOwn(ctx context.Context, principal identity.Principal, filter task.Filter) (Result, error) {
	page, err := a.control.List(ctx, principal, filter)
	if err != nil {
		return Result{}, err
	}
	if len(page.Items) > a.maxTotal {
		return Result{}, ErrResultLimitExceeded
	}
	result := Result{Items: make([]Item, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, view := range page.Items {
		result.Items = append(result.Items, Item{View: view, Owner: principal.Owner})
	}
	return result, nil
}

func (a *QueryAdapter) listSingle(ctx context.Context, principal identity.Principal, resolved authz.ResolvedScope, filter task.Filter) (Result, error) {
	narrowed, err := a.narrow(principal, resolved)
	if err != nil {
		return Result{}, err
	}
	page, err := a.control.List(ctx, narrowed, filter)
	if err != nil {
		return Result{}, err
	}
	if len(page.Items) > a.maxTotal {
		return Result{}, ErrResultLimitExceeded
	}
	result := Result{Items: make([]Item, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, view := range page.Items {
		result.Items = append(result.Items, Item{View: view, Owner: resolved.Owner})
	}
	return result, nil
}

func (a *QueryAdapter) listAggregated(ctx context.Context, principal identity.Principal, owners []authz.ResolvedScope, filter task.Filter) (Result, error) {
	if filter.After != "" {
		return Result{}, ErrCursorUnsupported
	}
	result := Result{Items: make([]Item, 0, a.maxTotal)}
	for _, resolved := range owners {
		narrowed, err := a.narrow(principal, resolved)
		if err != nil {
			return Result{}, err
		}
		remaining := a.maxTotal - len(result.Items)
		page, err := a.control.List(ctx, narrowed, boundedFilter(filter, remaining))
		if err != nil {
			return Result{}, err
		}
		if len(page.Items) > remaining {
			return Result{}, ErrResultLimitExceeded
		}
		if page.NextCursor != "" {
			return Result{}, ErrAggregationIncomplete
		}
		for _, view := range page.Items {
			result.Items = append(result.Items, Item{View: view, Owner: resolved.Owner})
		}
	}
	return result, nil
}

func (a *QueryAdapter) resolveOwners(ctx context.Context, principal identity.Principal, scopes []authz.ScopeRef) ([]authz.ResolvedScope, error) {
	if len(scopes) > authz.MaxResolvedOwners {
		return nil, authz.ErrScopeLimitExceeded
	}
	seen := make(map[identity.OwnerScope]struct{}, len(scopes))
	seenRefs := make(map[authz.ScopeRef]struct{}, len(scopes))
	owners := make([]authz.ResolvedScope, 0, len(scopes))
	for _, ref := range scopes {
		if _, exists := seenRefs[ref]; exists {
			continue
		}
		seenRefs[ref] = struct{}{}
		resolved, err := a.resolveScope(ctx, principal, ref)
		if err != nil {
			return nil, err
		}
		for _, scope := range resolved {
			if _, exists := seen[scope.Owner]; exists {
				continue
			}
			seen[scope.Owner] = struct{}{}
			owners = append(owners, scope)
		}
	}
	if len(owners) == 0 {
		return nil, authz.ErrEmptyResolvedScope
	}
	if len(owners) > authz.MaxResolvedOwners {
		return nil, authz.ErrScopeLimitExceeded
	}
	return owners, nil
}

// narrow revalidates the resolved scope at the adapter clock and delegates the
// actual principal narrowing to the single authz entry point.
func (a *QueryAdapter) narrow(principal identity.Principal, resolved authz.ResolvedScope) (identity.Principal, error) {
	now := a.now()
	if !resolved.Owner.Valid() {
		return identity.Principal{}, authz.ErrInvalidOwner
	}
	if !resolved.Capabilities.Valid() || resolved.ExpiresAt.IsZero() {
		return identity.Principal{}, authz.ErrInvalidResolvedScope
	}
	if now.IsZero() {
		return identity.Principal{}, authz.ErrScopeClockRequired
	}
	if !now.Before(resolved.ExpiresAt) {
		return identity.Principal{}, authz.ErrScopeExpired
	}
	return authz.NarrowPrincipal(principal, resolved)
}

// resolveScope uses Resolve for a single user scope and ResolveSet for
// multi-owner kinds, falling back to Resolve when the registered resolver is
// single-owner only. Unregistered kinds and resolver errors are propagated.
func (a *QueryAdapter) resolveScope(ctx context.Context, principal identity.Principal, ref authz.ScopeRef) ([]authz.ResolvedScope, error) {
	if !ref.Valid() {
		return nil, authz.ErrInvalidScope
	}
	if ref.Kind == authz.ScopeUser {
		resolved, err := a.scopes.Resolve(ctx, principal, ref)
		if err != nil {
			return nil, err
		}
		return []authz.ResolvedScope{resolved}, nil
	}
	set, err := a.scopes.ResolveSet(ctx, principal, ref, authz.MaxResolvedOwners)
	if err == nil {
		if len(set.Scopes) == 0 {
			return nil, authz.ErrEmptyResolvedScope
		}
		return set.Scopes, nil
	}
	if !errors.Is(err, authz.ErrInvalidScopeResolver) {
		return nil, err
	}
	resolved, resolveErr := a.scopes.Resolve(ctx, principal, ref)
	if resolveErr != nil {
		return nil, resolveErr
	}
	return []authz.ResolvedScope{resolved}, nil
}

func (a *QueryAdapter) ready(ctx context.Context, principal identity.Principal) error {
	if a == nil || a.control == nil || a.scopes == nil || a.now == nil {
		return ErrUnavailable
	}
	if ctx == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(principal.Subject()) == "" || !principal.Actor.Valid() || !principal.Owner.Valid() {
		return ErrPrincipalRequired
	}
	return nil
}

func boundedFilter(filter task.Filter, remaining int) task.Filter {
	bounded := filter
	bounded.Limit = boundedLimit(filter, remaining)
	return bounded
}

// boundedLimit asks for one extra row so an overflow is detected instead of
// being silently truncated. It never asks for more than the control plane can
// return in one page.
func boundedLimit(filter task.Filter, remaining int) int {
	limit := remaining + 1
	if limit > maxControlPageLimit {
		limit = maxControlPageLimit
	}
	if filter.Limit > 0 && filter.Limit < limit {
		return filter.Limit
	}
	return limit
}
