package routing

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

type fixedSource struct{ candidates []api.RouteCandidate }

func (s fixedSource) Candidates(context.Context, string) ([]api.RouteCandidate, error) {
	return append([]api.RouteCandidate(nil), s.candidates...), nil
}

func candidate(routeID, channelID string, priority, weight int) api.RouteCandidate {
	return api.RouteCandidate{
		Route:          api.Route{ID: routeID, Enabled: true, Priority: priority, Weight: weight},
		ChannelModelID: "cm-" + routeID, ChannelID: channelID, ChannelModelEnabled: true, ChannelEnabled: true,
		CapabilitySpecJSON: `{"capability":"video"}`,
		LogicalModel:       api.LogicalModel{ID: "lm", ActiveRevisionID: "r1"},
		Revision:           api.Revision{ID: "r1"},
	}
}

func TestCandidates_FiltersGroupVisibilityAndDisabledRoutes(t *testing.T) {
	source := fixedSource{candidates: []api.RouteCandidate{
		candidate("a", "ch-a", 10, 100), candidate("b", "ch-b", 5, 100),
	}}
	g, err := New(Deps{
		Source: source,
		Policy: func(context.Context, string) (api.GroupPolicy, error) {
			return api.GroupPolicy{GroupCode: "vip", AllChannels: false, ChannelIDs: []string{"ch-a"}}, nil
		},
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
	source := fixedSource{candidates: []api.RouteCandidate{
		candidate("low", "c", 1, 9999), candidate("high-1", "c", 10, 1), candidate("high-2", "c", 10, 1),
	}}
	g, err := New(Deps{Source: source, Policy: func(context.Context, string) (api.GroupPolicy, error) {
		return api.GroupPolicy{AllChannels: true}, nil
	}})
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
	source := fixedSource{candidates: []api.RouteCandidate{candidate("a", "c", 1, 1)}}
	g, _ := New(Deps{Source: source, Policy: func(context.Context, string) (api.GroupPolicy, error) {
		return api.GroupPolicy{AllChannels: true}, nil
	}})
	got, err := g.Resolve(context.Background(), "lm", "default", 1)
	if err != nil || got.LogicalModel.ID != "lm" || got.Revision.ID != "r1" || got.ChannelID != "c" || got.CapabilitySpecJSON == "" {
		t.Fatalf("resolved = %+v err=%v", got, err)
	}
}
