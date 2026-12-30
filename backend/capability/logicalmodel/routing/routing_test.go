package routing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/capabilityguard"
)

type fixedSource struct{ candidates []api.RouteCandidate }

func (s fixedSource) Candidates(context.Context, string) ([]api.RouteCandidate, error) {
	return append([]api.RouteCandidate(nil), s.candidates...), nil
}

type fixedChannels map[string]api.ChannelAccess

func (c fixedChannels) ChannelAccess(_ context.Context, channelModelID string) (api.ChannelAccess, error) {
	access, ok := c[channelModelID]
	if !ok {
		return api.ChannelAccess{}, api.ErrNotFound
	}
	return access, nil
}

type failingChannels struct{ err error }

func (c failingChannels) ChannelAccess(context.Context, string) (api.ChannelAccess, error) {
	return api.ChannelAccess{}, c.err
}

func candidate(routeID, channelID string, priority, weight int) api.RouteCandidate {
	return api.RouteCandidate{
		Route:          api.Route{ID: routeID, Enabled: true, Priority: priority, Weight: weight},
		ChannelModelID: "cm-" + routeID, ChannelID: channelID, ChannelModelEnabled: true, ChannelEnabled: true,
		CapabilitySpec:  json.RawMessage(`{"capability":"video"}`),
		LogicalModel:       api.LogicalModel{ID: "lm", ActiveRevisionID: "r1"},
		Revision:           api.Revision{ID: "r1"},
	}
}

func channelsFor(candidates ...api.RouteCandidate) fixedChannels {
	out := make(fixedChannels, len(candidates))
	for _, item := range candidates {
		out[item.ChannelModelID] = api.ChannelAccess{
			ChannelID: item.ChannelID, ChannelEnabled: item.ChannelEnabled, ChannelModelEnabled: item.ChannelModelEnabled,
		}
	}
	return out
}

func TestCandidates_FiltersGroupVisibilityAndDisabledRoutes(t *testing.T) {
	items := []api.RouteCandidate{candidate("a", "ch-a", 10, 100), candidate("b", "ch-b", 5, 100)}
	source := fixedSource{candidates: items}
	g, err := New(Deps{
		Source:   source,
		Channels: channelsFor(items...),
		Policy: func(context.Context, string) (api.GroupPolicy, error) {
			return api.GroupPolicy{GroupCode: "vip", AllChannels: false, ChannelIDs: []string{"ch-a"}}, nil
		},
		Covers: capabilityguard.Covers,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.Candidates(context.Background(), "lm", "vip")
	if err != nil || len(got) != 1 || got[0].Route.ID != "a" {
		t.Fatalf("filtered candidates = %+v err=%v", got, err)
	}
}

func TestSelect_PriorityBeforeWeightAndRejectsEmpty(t *testing.T) {
	items := []api.RouteCandidate{
		candidate("low", "c", 1, 9999), candidate("high-1", "c", 10, 1), candidate("high-2", "c", 10, 1),
	}
	source := fixedSource{candidates: items}
	g, err := New(Deps{Source: source, Channels: channelsFor(items...), Policy: func(context.Context, string) (api.GroupPolicy, error) {
		return api.GroupPolicy{AllChannels: true}, nil
	}, Covers: capabilityguard.Covers})
	if err != nil {
		t.Fatal(err)
	}
	cands, _ := g.Candidates(context.Background(), "lm", "default")
	seen := map[string]bool{}
	for seed := int64(0); seed < 20; seed++ {
		got, err := g.Select(cands, seed)
		if err != nil {
			t.Fatal(err)
		}
		if got.Route.Priority != 10 {
			t.Fatalf("selected lower priority: %+v", got.Route)
		}
		seen[got.Route.ID] = true
	}
	if !seen["high-1"] || !seen["high-2"] {
		t.Fatalf("weighted selection never reached both equal top routes: %v", seen)
	}
	if _, err := g.Select(nil, 0); !errors.Is(err, api.ErrNoRoute) {
		t.Fatalf("empty selection = %v", err)
	}
}

func TestResolve_ReturnsPublishedRevisionSnapshot(t *testing.T) {
	items := []api.RouteCandidate{candidate("a", "c", 1, 1)}
	source := fixedSource{candidates: items}
	g, _ := New(Deps{Source: source, Channels: channelsFor(items...), Policy: func(context.Context, string) (api.GroupPolicy, error) {
		return api.GroupPolicy{AllChannels: true}, nil
	}, Covers: capabilityguard.Covers})
	got, err := g.Resolve(context.Background(), "lm", "default", 1)
	if err != nil || got.LogicalModel.ID != "lm" || got.Revision.ID != "r1" || got.ChannelID != "c" || len(got.CapabilitySpec) == 0 {
		t.Fatalf("resolved = %+v err=%v", got, err)
	}
}

func TestCandidates_UsesChannelAccessAndPropagatesReadFailures(t *testing.T) {
	items := []api.RouteCandidate{
		candidate("enabled", "ch-1", 30, 100),
		candidate("model-off", "ch-2", 20, 100),
		candidate("channel-off", "ch-3", 10, 100),
		candidate("missing", "ch-4", 40, 100),
	}
	channels := channelsFor(items...)
	channels["cm-model-off"] = api.ChannelAccess{ChannelID: "ch-2", ChannelModelEnabled: false, ChannelEnabled: true}
	channels["cm-channel-off"] = api.ChannelAccess{ChannelID: "ch-3", ChannelModelEnabled: true, ChannelEnabled: false}
	delete(channels, "cm-missing")
	g, err := New(Deps{Source: fixedSource{candidates: items}, Channels: channels,
		Policy: func(context.Context, string) (api.GroupPolicy, error) {
			return api.GroupPolicy{AllChannels: true}, nil
		}, Covers: capabilityguard.Covers})
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.Candidates(context.Background(), "lm", "default")
	if err != nil || len(got) != 1 || got[0].Route.ID != "enabled" || got[0].ChannelID != "ch-1" {
		t.Fatalf("candidates = %+v err=%v", got, err)
	}

	readErr := errors.New("channel read failed")
	failing, err := New(Deps{Source: fixedSource{candidates: items}, Channels: failingChannels{err: readErr},
		Policy: func(context.Context, string) (api.GroupPolicy, error) {
			return api.GroupPolicy{AllChannels: true}, nil
		}, Covers: capabilityguard.Covers})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failing.Candidates(context.Background(), "lm", "default"); !errors.Is(err, readErr) {
		t.Fatalf("channel read failure = %v, want propagated error", err)
	}
}

func TestCandidates_FiltersInsufficientCapability(t *testing.T) {
	items := []api.RouteCandidate{candidate("ok", "ch-ok", 10, 100), candidate("weak", "ch-weak", 20, 100)}
	for i := range items {
		items[i].CapabilitySpec = json.RawMessage(`{"version":1,"capability":"video","resolutions":[{"name":"1080p","width":1920,"height":1080}]}`)
	}
	channels := channelsFor(items...)
	channels["cm-ok"] = api.ChannelAccess{ChannelID: "ch-ok", ChannelEnabled: true, ChannelModelEnabled: true,
		CapabilityConfig: json.RawMessage(`{"version":1,"capability":"video","resolutions":[{"name":"720p","width":1280,"height":720},{"name":"1080p","width":1920,"height":1080}]}`)}
	channels["cm-weak"] = api.ChannelAccess{ChannelID: "ch-weak", ChannelEnabled: true, ChannelModelEnabled: true,
		CapabilityConfig: json.RawMessage(`{"version":1,"capability":"video","resolutions":[{"name":"720p","width":1280,"height":720}]}`)}
	g, err := New(Deps{Source: fixedSource{candidates: items}, Channels: channels,
		Policy: func(context.Context, string) (api.GroupPolicy, error) { return api.GroupPolicy{AllChannels: true}, nil },
		Covers: capabilityguard.Covers})
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.Candidates(context.Background(), "lm", "default")
	if err != nil || len(got) != 1 || got[0].Route.ID != "ok" {
		t.Fatalf("candidates = %+v err=%v, want only the covered route", got, err)
	}
	chosen, err := g.Select(got, 1)
	if err != nil || chosen.Route.ID != "ok" {
		t.Fatalf("select = %+v err=%v, want the remaining covered route", chosen, err)
	}
}

func TestNew_RejectsMissingCovers(t *testing.T) {
	if _, err := New(Deps{Source: fixedSource{}, Channels: channelsFor(),
		Policy: func(context.Context, string) (api.GroupPolicy, error) {
			return api.GroupPolicy{}, nil
		}}); err == nil {
		t.Fatal("nil Covers port accepted")
	}
}

func TestNew_RejectsMissingChannelsPort(t *testing.T) {
	if _, err := New(Deps{Source: fixedSource{}, Policy: func(context.Context, string) (api.GroupPolicy, error) {
		return api.GroupPolicy{}, nil
	}, Covers: capabilityguard.Covers}); err == nil {
		t.Fatal("nil Channels port accepted")
	}
}

func TestEvaluate_ReportsExclusionReasonsAndDerivesCandidates(t *testing.T) {
	ok := candidate("ok", "ch-ok", 10, 100)
	disabled := candidate("off", "ch-off", 20, 100)
	disabled.Route.Enabled = false
	missing := candidate("missing", "ch-missing", 15, 100)
	disabledChannel := candidate("ch-down", "ch-down", 5, 100)
	channels := channelsFor(ok, disabledChannel)
	channels["cm-ch-down"] = api.ChannelAccess{ChannelID: "ch-down", ChannelEnabled: false, ChannelModelEnabled: true}
	g, err := New(Deps{Source: fixedSource{candidates: []api.RouteCandidate{ok, disabled, missing, disabledChannel}},
		Channels: channels,
		Policy:   func(context.Context, string) (api.GroupPolicy, error) { return api.GroupPolicy{AllChannels: true}, nil },
		Covers:   capabilityguard.Covers})
	if err != nil {
		t.Fatal(err)
	}
	evaluations, err := g.Evaluate(context.Background(), "lm", "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(evaluations) != 4 || evaluations[0].Candidate.Route.ID != "off" ||
		evaluations[1].Candidate.Route.ID != "missing" || evaluations[2].Candidate.Route.ID != "ok" ||
		!evaluations[2].InPool {
		t.Fatalf("evaluations = %+v", evaluations)
	}
	reasons := map[string][]string{}
	for _, ev := range evaluations {
		reasons[ev.Candidate.Route.ID] = ev.Reasons
	}
	if len(reasons["off"]) != 1 || reasons["off"][0] != api.RouteReasonRouteDisabled ||
		len(reasons["missing"]) != 1 || reasons["missing"][0] != api.RouteReasonChannelModelMissing ||
		len(reasons["ch-down"]) != 1 || reasons["ch-down"][0] != api.RouteReasonChannelDisabled {
		t.Fatalf("reasons = %+v", reasons)
	}
	candidates, err := g.Candidates(context.Background(), "lm", "default")
	if err != nil || len(candidates) != 1 || candidates[0].Route.ID != "ok" {
		t.Fatalf("candidates = %+v err=%v", candidates, err)
	}
}
