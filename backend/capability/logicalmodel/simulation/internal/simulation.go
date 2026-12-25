package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/logicalmodel/api"
)

// Deps is the closed dependency statement of the simulation invariant.
type Deps struct {
	Evaluate func(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error)
	Select   func(candidates []api.RouteCandidate, seed int64) (api.RouteCandidate, error)
	Covers   func(actualJSON, promisedJSON string) bool
}

// T evaluates simulation intents and admin availability projections using the
// injected routing and capability-coverage operations.
type T struct {
	evaluate func(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error)
	selectFn func(candidates []api.RouteCandidate, seed int64) (api.RouteCandidate, error)
	covers   func(actualJSON, promisedJSON string) bool
}

// New validates the injected single-source operations.
func New(deps Deps) (*T, error) {
	if deps.Evaluate == nil || deps.Select == nil || deps.Covers == nil {
		return nil, errors.New("logicalmodel/simulation: Evaluate, Select and Covers are required")
	}
	return &T{evaluate: deps.Evaluate, selectFn: deps.Select, covers: deps.Covers}, nil
}

// Validate normalizes the intent and checks its capability, operation and
// reference-input counts before any store or channel read happens.
func (t *T) Validate(intent api.SimulationIntent) (api.SimulationIntent, error) {
	intent.Capability = strings.ToLower(strings.TrimSpace(intent.Capability))
	intent.Operation = strings.TrimSpace(intent.Operation)
	switch intent.Capability {
	case api.CapabilityText, api.CapabilityImage, api.CapabilityVideo, api.CapabilityAudio:
	default:
		return api.SimulationIntent{}, fmt.Errorf("%w: capability must be text, image, video or audio", api.ErrInvalid)
	}
	if intent.Operation == "" {
		return api.SimulationIntent{}, fmt.Errorf("%w: operation is required", api.ErrInvalid)
	}
	for name, raw := range intent.Input {
		if _, ok := NonNegativeCount(raw); !ok {
			return api.SimulationIntent{}, fmt.Errorf("%w: input %q must be a non-negative integer count", api.ErrInvalid, name)
		}
	}
	return intent, nil
}

// NonNegativeCount accepts the integral JSON number shapes produced by decode.
func NonNegativeCount(raw any) (int, bool) {
	var number float64
	switch v := raw.(type) {
	case float64:
		number = v
	case float32:
		number = float64(v)
	case int:
		number = float64(v)
	case int64:
		number = float64(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 0, false
		}
		number = float64(parsed)
	default:
		return 0, false
	}
	if number < 0 || math.Trunc(number) != number || number > float64(math.MaxInt32) {
		return 0, false
	}
	return int(number), true
}

// Simulate builds per-route diagnostics from the single routing evaluation and
// chooses the weighted selected candidate with routing's Select operation.
// intentJSON is the validated intent projected as a capability promise by the
// facade, so capabilityguard.Covers remains the only capability matcher.
func (t *T) Simulate(ctx context.Context, model api.LogicalModel, revision api.Revision, intent api.SimulationIntent, intentJSON string) (api.SimulationResult, error) {
	evaluations, err := t.evaluate(ctx, model.ID, "default")
	if err != nil {
		return api.SimulationResult{}, err
	}

	productMatch := false
	productMatchReasons := []string{}
	if revision.ID == "" {
		productMatchReasons = append(productMatchReasons, api.AvailabilityNoRevision)
	} else if !t.covers(string(revision.CapabilitySpec), intentJSON) {
		productMatchReasons = append(productMatchReasons, api.RouteReasonIntentNotCovered)
	} else {
		productMatch = true
	}

	result := api.SimulationResult{
		ModelID:             model.ID,
		Capability:          intent.Capability,
		Operation:           intent.Operation,
		ProductMatch:        productMatch,
		ProductMatchReasons: productMatchReasons,
		Candidates:          make([]api.SimulationCandidate, 0, len(evaluations)),
	}
	matched := make([]api.RouteCandidate, 0, len(evaluations))
	hasConflict := false
	for _, ev := range evaluations {
		candidate := api.SimulationCandidate{
			RouteID:              ev.Candidate.Route.ID,
			ChannelModelID:       ev.Candidate.ChannelModelID,
			ChannelID:            ev.Candidate.ChannelID,
			Enabled:              ev.Candidate.Route.Enabled,
			Priority:             ev.Candidate.Route.Priority,
			Weight:               ev.Candidate.Route.Weight,
			ChannelEnabled:       ev.Candidate.ChannelEnabled,
			ChannelModelEnabled:  ev.Candidate.ChannelModelEnabled,
			CapabilityConfig:     ev.Candidate.CapabilityConfig,
			CapabilitySpec:       ev.Candidate.CapabilitySpec,
			InPool:               ev.InPool,
			Reasons:              append([]string(nil), ev.Reasons...),
		}
		if contains(ev.Reasons, api.RouteReasonCapabilityConflict) {
			hasConflict = true
		}
		if ev.InPool {
			channelMatch := t.covers(string(ev.Candidate.CapabilityConfig), intentJSON)
			candidate.Matched = productMatch && channelMatch
			if !candidate.Matched {
				candidate.Reasons = append(candidate.Reasons, api.RouteReasonIntentNotCovered)
			}
			if candidate.Matched {
				matched = append(matched, ev.Candidate)
			}
		}
		result.Candidates = append(result.Candidates, candidate)
	}

	selected, err := t.selectFn(matched, 0)
	if err != nil && !errors.Is(err, api.ErrNoRoute) {
		return api.SimulationResult{}, err
	}
	if err == nil {
		result.SelectedRouteID = selected.Route.ID
		for i := range result.Candidates {
			result.Candidates[i].Selected = result.Candidates[i].RouteID == selected.Route.ID
		}
	}

	switch {
	case result.SelectedRouteID != "":
		result.ErrorCategory = ""
	case len(evaluations) == 0:
		result.ErrorCategory = api.AvailabilityNoRoute
	case revision.ID == "":
		result.ErrorCategory = api.AvailabilityNoRevision
	case !productMatch:
		result.ErrorCategory = api.AvailabilityIntentUnsupported
	case hasConflict:
		result.ErrorCategory = api.AvailabilityCapabilityConflict
	default:
		result.ErrorCategory = api.AvailabilityNoRoute
	}
	return result, nil
}

// Project enriches an AdminModelView with route availability facts and the
// capability-source error classification, failing closed on channel read errors.
func (t *T) Project(ctx context.Context, model api.LogicalModel, view api.AdminModelView) api.AdminModelView {
	evaluations, err := t.evaluate(ctx, model.ID, "default")
	if err != nil {
		switch {
		case errors.Is(err, api.ErrGroupNotFound):
			view.RouteError = api.AvailabilityGroupUnavailable
		case errors.Is(err, api.ErrChannelDirectoryUnavailable):
			view.RouteError = api.AvailabilityChannelReadFailed
		default:
			view.RouteError = api.AvailabilityChannelReadFailed
		}
		view.CapabilitySourceError = view.RouteError
		return view
	}

	routes := make([]api.AdminRouteView, 0, len(evaluations))
	available := 0
	hasConflict := false
	for _, ev := range evaluations {
		conflict := contains(ev.Reasons, api.RouteReasonCapabilityConflict)
		if conflict {
			hasConflict = true
		}
		if ev.InPool {
			available++
		}
		routes = append(routes, api.AdminRouteView{
			RouteID:             ev.Candidate.Route.ID,
			ChannelModelID:      ev.Candidate.ChannelModelID,
			ChannelID:           ev.Candidate.ChannelID,
			Enabled:             ev.Candidate.Route.Enabled,
			Priority:            ev.Candidate.Route.Priority,
			Weight:              ev.Candidate.Route.Weight,
			ChannelEnabled:      ev.Candidate.ChannelEnabled,
			ChannelModelEnabled: ev.Candidate.ChannelModelEnabled,
			CapabilityConflict:  conflict,
			Reason:              strings.Join(ev.Reasons, ","),
		})
	}
	view.Routes = routes
	view.RouteAvailable = model.Enabled && model.ActiveRevisionID != "" && available > 0

	switch {
	case !model.Enabled:
		view.RouteError = api.AvailabilityModelDisabled
		view.CapabilitySourceError = api.AvailabilityModelDisabled
	case model.ActiveRevisionID == "":
		view.RouteError = api.AvailabilityNoRevision
		view.CapabilitySourceError = api.AvailabilityNoRevision
	case len(evaluations) == 0:
		view.RouteError = api.AvailabilityNoRoute
		view.CapabilitySourceError = api.AvailabilityNoRoute
	case available == 0 && hasConflict:
		view.RouteError = api.AvailabilityCapabilityConflict
		view.CapabilitySourceError = api.AvailabilityCapabilityConflict
	case available == 0:
		view.RouteError = api.AvailabilityNoRoute
		view.CapabilitySourceError = api.AvailabilityNoRoute
	default:
		view.RouteError = ""
		view.CapabilitySourceError = ""
	}
	return view
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
