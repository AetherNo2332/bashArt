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

// Channels is the channel access port applied to each candidate route.
type Channels interface {
	ChannelAccess(ctx context.Context, channelModelID string) (api.ChannelAccess, error)
}

// Deps is the routing constructor input. Covers is the injected pure
// capability-coverage predicate (actual channel JSON, promised revision JSON);
// injecting it keeps this internal package free of sibling facade imports.
type Deps struct {
	Source   Source
	Channels Channels
	Policy   func(ctx context.Context, code string) (api.GroupPolicy, error)
	Covers   func(actualJSON, promisedJSON string) bool
}

// T filters and selects candidates.
type T struct {
	source   Source
	channels Channels
	policy   func(ctx context.Context, code string) (api.GroupPolicy, error)
	covers   func(actualJSON, promisedJSON string) bool
}

// New validates the port and policy function.
func New(deps Deps) (*T, error) {
	if deps.Source == nil || deps.Channels == nil || deps.Policy == nil || deps.Covers == nil {
		return nil, errors.New("logicalmodel/routing: Source, Channels, Policy and Covers are required")
	}
	return &T{source: deps.Source, channels: deps.Channels, policy: deps.Policy, covers: deps.Covers}, nil
}

// Evaluate is the single routing pass over all configured routes. It records
// the channel capability fact snapshot and the reason codes that keep a route
// out of the permitted pool; Candidates is derived from its InPool flags.
func (t *T) Evaluate(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error) {
	if t.channels == nil {
		return nil, api.ErrChannelDirectoryUnavailable
	}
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
	out := make([]api.RouteEvaluation, 0, len(raw))
	for _, item := range raw {
		ev := api.RouteEvaluation{Candidate: item}
		switch {
		case !item.Route.Enabled:
			ev.Reasons = append(ev.Reasons, api.RouteReasonRouteDisabled)
		case item.Route.Weight <= 0:
			ev.Reasons = append(ev.Reasons, api.RouteReasonWeightInvalid)
		default:
			access, err := t.channels.ChannelAccess(ctx, item.ChannelModelID)
			if errors.Is(err, api.ErrNotFound) {
				ev.Reasons = append(ev.Reasons, api.RouteReasonChannelModelMissing)
			} else if err != nil {
				return nil, err
			} else {
				ev.Candidate.ChannelID = access.ChannelID
				ev.Candidate.ChannelEnabled = access.ChannelEnabled
				ev.Candidate.ChannelModelEnabled = access.ChannelModelEnabled
				ev.Candidate.CapabilityConfigJSON = access.CapabilityConfigJSON
				switch {
				case !access.ChannelEnabled:
					ev.Reasons = append(ev.Reasons, api.RouteReasonChannelDisabled)
				case !access.ChannelModelEnabled:
					ev.Reasons = append(ev.Reasons, api.RouteReasonChannelModelDisabled)
				case !policy.AllChannels && !allowed[access.ChannelID]:
					ev.Reasons = append(ev.Reasons, api.RouteReasonGroupChannelDenied)
					// 路由期纵深防御：发布后渠道能力被改小时，承诺不再被覆盖的候选直接淘汰。
				case !t.covers(access.CapabilityConfigJSON, item.CapabilitySpecJSON):
					ev.Reasons = append(ev.Reasons, api.RouteReasonCapabilityConflict)
				}
			}
		}
		ev.InPool = len(ev.Reasons) == 0
		out = append(out, ev)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Candidate.Route.Priority != out[j].Candidate.Route.Priority {
			return out[i].Candidate.Route.Priority > out[j].Candidate.Route.Priority
		}
		return out[i].Candidate.Route.ID < out[j].Candidate.Route.ID
	})
	return out, nil
}

// Candidates applies group visibility, enabled flags and priority ordering.
func (t *T) Candidates(ctx context.Context, modelID, groupCode string) ([]api.RouteCandidate, error) {
	evaluations, err := t.Evaluate(ctx, modelID, groupCode)
	if err != nil {
		return nil, err
	}
	out := make([]api.RouteCandidate, 0, len(evaluations))
	for _, ev := range evaluations {
		if ev.InPool {
			out = append(out, ev.Candidate)
		}
	}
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
