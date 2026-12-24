// axis: logicalmodel.routing | root: T

package routing

import (
	"context"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/routing/internal"
)

// Source provides the logicalmodel-owned route rows before channel facts.
type Source interface {
	Candidates(ctx context.Context, modelID string) ([]api.RouteCandidate, error)
}

// Channels is the read-only port supplying channel access facts for a route's
// channel model. ErrNotFound means the route's channel model is not available.
type Channels interface {
	ChannelAccess(ctx context.Context, channelModelID string) (api.ChannelAccess, error)
}

// Deps is the routing dependency statement. Policy is a narrow function over
// api.GroupPolicy, keeping this subpackage free of a group-service instance.
// Covers is the injected pure capability-coverage predicate; it is a func value
// rather than a sibling import so this facade stays free of sibling packages.
type Deps struct {
	Source   Source
	Channels Channels
	Policy   func(ctx context.Context, code string) (api.GroupPolicy, error)
	Covers   func(actualJSON, promisedJSON string) bool
}

// T filters candidates by group visibility and selects by priority/weight.
type T struct {
	inner *internal.T
}

// New validates the audit-free routing dependencies.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Source: deps.Source, Channels: deps.Channels, Policy: deps.Policy, Covers: deps.Covers})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Candidates returns permitted candidates in priority order.
func (t *T) Candidates(ctx context.Context, modelID, groupCode string) ([]api.RouteCandidate, error) {
	return t.inner.Candidates(ctx, modelID, groupCode)
}

// Evaluate returns every configured route with its channel facts and exclusion
// reasons. Candidates derives from the same pass.
func (t *T) Evaluate(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error) {
	return t.inner.Evaluate(ctx, modelID, groupCode)
}

// Select deterministically picks one weighted candidate inside the top priority.
func (t *T) Select(candidates []api.RouteCandidate, seed int64) (api.RouteCandidate, error) {
	return t.inner.Select(candidates, seed)
}

// Resolve returns the locked route snapshot.
func (t *T) Resolve(ctx context.Context, modelID, groupCode string, seed int64) (api.ResolvedRoute, error) {
	candidates, err := t.inner.Candidates(ctx, modelID, groupCode)
	if err != nil {
		return api.ResolvedRoute{}, err
	}
	chosen, err := t.inner.Select(candidates, seed)
	if err != nil {
		return api.ResolvedRoute{}, err
	}
	return api.ResolvedRoute{
		LogicalModel: chosen.LogicalModel, Revision: chosen.Revision, Route: chosen.Route,
		ChannelModelID: chosen.ChannelModelID, ChannelID: chosen.ChannelID,
		CapabilitySpecJSON: chosen.CapabilitySpecJSON,
	}, nil
}
