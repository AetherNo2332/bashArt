package internal

import (
	"context"
	"errors"
	"math/rand"
	"sort"

	"bashart/backend/capability/logicalmodel/api"
)

// Source is the raw candidate port.
type Source interface {
	Candidates(ctx context.Context, modelID string) ([]api.RouteCandidate, error)
}

// Deps is the routing constructor input.
type Deps struct {
	Source Source
	Policy func(ctx context.Context, code string) (api.GroupPolicy, error)
}

// T filters and selects candidates.
type T struct {
	source Source
	policy func(ctx context.Context, code string) (api.GroupPolicy, error)
}

// New validates the port and policy function.
func New(deps Deps) (*T, error) {
	if deps.Source == nil || deps.Policy == nil {
		return nil, errors.New("logicalmodel/routing: Source and Policy are required")
	}
	return &T{source: deps.Source, policy: deps.Policy}, nil
}

// Candidates applies group visibility, enabled flags and priority ordering.
func (t *T) Candidates(ctx context.Context, modelID, groupCode string) ([]api.RouteCandidate, error) {
	if groupCode == "" {
		groupCode = "default"
	}
	policy, err := t.policy(ctx, groupCode)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(policy.ChannelIDs))
	for _, id := range policy.ChannelIDs {
		allowed[id] = true
	}
	raw, err := t.source.Candidates(ctx, modelID)
	if err != nil {
		return nil, err
	}
	out := make([]api.RouteCandidate, 0, len(raw))
	for _, item := range raw {
		if !item.Route.Enabled || item.Route.Weight <= 0 {
			continue
		}
		if !item.ChannelEnabled || !item.ChannelModelEnabled {
			continue
		}
		if !policy.AllChannels && !allowed[item.ChannelID] {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Route.Priority != out[j].Route.Priority {
			return out[i].Route.Priority > out[j].Route.Priority
		}
		return out[i].Route.ID < out[j].Route.ID
	})
	return out, nil
}

// Select chooses only among the highest priority; weights within that priority
// are applied with a deterministic local PRNG (no package-level state).
func (t *T) Select(candidates []api.RouteCandidate, seed int64) (api.RouteCandidate, error) {
	usable := make([]api.RouteCandidate, 0, len(candidates))
	topPriority := 0
	first := true
	for _, item := range candidates {
		if !item.Route.Enabled || item.Route.Weight <= 0 || !item.ChannelEnabled || !item.ChannelModelEnabled {
			continue
		}
		if first || item.Route.Priority > topPriority {
			topPriority = item.Route.Priority
			first = false
		}
	}
	var total int64
	for _, item := range candidates {
		if item.Route.Enabled && item.Route.Weight > 0 && item.ChannelEnabled && item.ChannelModelEnabled && item.Route.Priority == topPriority && !first {
			usable = append(usable, item)
			total += int64(item.Route.Weight)
		}
	}
	if len(usable) == 0 || total <= 0 {
		return api.RouteCandidate{}, api.ErrNoRoute
	}
	target := rand.New(rand.NewSource(seed ^ 0x5eed)).Int63n(total)
	for _, item := range usable {
		if target < int64(item.Route.Weight) {
			return item, nil
		}
		target -= int64(item.Route.Weight)
	}
	return usable[len(usable)-1], nil
}
