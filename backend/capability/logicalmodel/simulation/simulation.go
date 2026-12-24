// axis: logicalmodel.simulation | root: T

// Package simulation evaluates admin route-simulation intents and projects
// route availability into the admin model directory view. It owns no routing
// or capability rules of its own: both are injected from routing and
// capabilityguard by the domain root.
package simulation

import (
	"context"
	"encoding/json"
	"fmt"

	generationapi "bashart/backend/capability/generation/api"
	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/simulation/internal"
)

// Deps is the closed dependency statement. Evaluate, Select and Covers are the
// single routing and capability-matching implementations supplied by module.go.
type Deps struct {
	Evaluate func(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error)
	Select   func(candidates []api.RouteCandidate, seed int64) (api.RouteCandidate, error)
	Covers   func(actualJSON, promisedJSON string) bool
}

// T is the simulation and availability-diagnostic facade.
type T struct {
	inner *internal.T
}

// New validates the injected routing/capability operations.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Evaluate: deps.Evaluate, Select: deps.Select, Covers: deps.Covers})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Validate normalizes and validates a simulation intent before any lookup.
func (t *T) Validate(intent api.SimulationIntent) (api.SimulationIntent, error) {
	return t.inner.Validate(intent)
}

// Simulate reports every configured route with its capability hit/miss reasons
// and the weighted candidate selected from the matched in-pool routes.
func (t *T) Simulate(ctx context.Context, model api.LogicalModel, revision api.Revision, intent api.SimulationIntent) (api.SimulationResult, error) {
	intentJSON, err := intentSpec(intent)
	if err != nil {
		return api.SimulationResult{}, err
	}
	return t.inner.Simulate(ctx, model, revision, intent, intentJSON)
}

// intentSpec expresses the validated intent as a capability promise so the
// existing capabilityguard.Covers check is the only capability matcher.
func intentSpec(intent api.SimulationIntent) (string, error) {
	spec := generationapi.CapabilitySpec{
		Version:    1,
		Capability: intent.Capability,
		Operations: []string{intent.Operation},
		Inputs:     make(map[string]generationapi.InputConstraint, len(intent.Input)),
	}
	for name, raw := range intent.Input {
		count, ok := internal.NonNegativeCount(raw)
		if !ok {
			return "", fmt.Errorf("%w: input %q must be a non-negative integer count", api.ErrInvalid, name)
		}
		spec.Inputs[name] = generationapi.InputConstraint{Min: count, Max: count}
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return "", fmt.Errorf("%w: intent: %v", api.ErrInvalid, err)
	}
	return string(raw), nil
}

// Project enriches the existing admin model view with route availability and
// configuration error classifications, without introducing a second projection
// type or reading channel credentials.
func (t *T) Project(ctx context.Context, model api.LogicalModel, view api.AdminModelView) api.AdminModelView {
	return t.inner.Project(ctx, model, view)
}
