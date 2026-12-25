package simulation

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/capabilityguard"
)

func eval(routeID, channelModelID string, priority, weight int, inPool bool, reasons ...string) api.RouteEvaluation {
	return api.RouteEvaluation{
		Candidate: api.RouteCandidate{
			Route:                api.Route{ID: routeID, Enabled: true, Priority: priority, Weight: weight},
			ChannelModelID:       channelModelID,
			ChannelID:            "ch-1",
			ChannelEnabled:       true,
			ChannelModelEnabled:  true,
			Revision:             api.Revision{ID: "r1", CapabilitySpec: json.RawMessage(`{"version":1,"capability":"video","operations":["text_to_video"],"inputs":{"image":{"min":0,"max":3}}}`)},
			CapabilitySpec:       json.RawMessage(`{"version":1,"capability":"video","operations":["text_to_video"],"inputs":{"image":{"min":0,"max":3}}}`),
			CapabilityConfig:     json.RawMessage(`{"version":1,"capability":"video","operations":["text_to_video","image_to_video"],"inputs":{"image":{"min":0,"max":3}}}`),
		},
		InPool:  inPool,
		Reasons: reasons,
	}
}

func newFixture(evaluations []api.RouteEvaluation, evaluateErr error) *T {
	svc, err := New(Deps{
		Evaluate: func(context.Context, string, string) ([]api.RouteEvaluation, error) {
			return evaluations, evaluateErr
		},
		Select: func(candidates []api.RouteCandidate, _ int64) (api.RouteCandidate, error) {
			if len(candidates) == 0 {
				return api.RouteCandidate{}, api.ErrNoRoute
			}
			return candidates[0], nil
		},
		Covers: capabilityguard.Covers,
	})
	if err != nil {
		panic(err)
	}
	return svc
}

func TestValidateChecksCapabilityOperationAndInputCounts(t *testing.T) {
	svc := newFixture(nil, nil)
	got, err := svc.Validate(api.SimulationIntent{
		Capability: " VIDEO ", Operation: " text_to_video ", Input: map[string]any{"image": float64(2)},
	})
	if err != nil || got.Capability != "video" || got.Operation != "text_to_video" {
		t.Fatalf("valid intent = %+v err=%v", got, err)
	}
	cases := []api.SimulationIntent{
		{Capability: "other", Operation: "text_to_video"},
		{Capability: "video", Operation: "  "},
		{Capability: "video", Operation: "text_to_video", Input: map[string]any{"image": float64(-1)}},
		{Capability: "video", Operation: "text_to_video", Input: map[string]any{"image": "two"}},
	}
	for _, intent := range cases {
		if _, err := svc.Validate(intent); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("validate(%+v) = %v, want ErrInvalid", intent, err)
		}
	}
}

func TestSimulateHitMissReasonsAndSelection(t *testing.T) {
	svc := newFixture([]api.RouteEvaluation{
		eval("r-hit", "cm-hit", 10, 100, true),
		eval("r-miss", "cm-miss", 5, 50, false, api.RouteReasonCapabilityConflict),
	}, nil)
	model := api.LogicalModel{ID: "m1", Capability: "video", ActiveRevisionID: "r1"}
	revision := api.Revision{ID: "r1", CapabilitySpec: json.RawMessage(`{"version":1,"capability":"video","operations":["text_to_video"],"inputs":{"image":{"min":0,"max":3}}}`)}
	intent, err := svc.Validate(api.SimulationIntent{Capability: "video", Operation: "text_to_video", Input: map[string]any{"image": float64(1)}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.Simulate(context.Background(), model, revision, intent)
	if err != nil {
		t.Fatal(err)
	}
	if !result.ProductMatch || result.SelectedRouteID != "r-hit" || result.ErrorCategory != "" {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Candidates) != 2 || !result.Candidates[0].Matched || !result.Candidates[0].Selected ||
		result.Candidates[1].Matched || len(result.Candidates[1].Reasons) != 1 ||
		result.Candidates[1].Reasons[0] != api.RouteReasonCapabilityConflict {
		t.Fatalf("candidates = %+v", result.Candidates)
	}
	if len(result.Candidates[0].CapabilityConfig) == 0 || result.Candidates[0].Priority != 10 || result.Candidates[0].Weight != 100 {
		t.Fatalf("candidate facts missing: %+v", result.Candidates[0])
	}
	// No channel key or credential fields may leak into the response body.
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"api_key", "secret", "credential", "access_key"} {
		if contains(string(raw), forbidden) {
			t.Fatalf("simulation result leaked %q: %s", forbidden, raw)
		}
	}
}

func TestSimulateIntentNotCoveredAndNoRouteClassification(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Capability: "video", ActiveRevisionID: "r1"}
	revision := api.Revision{ID: "r1", CapabilitySpec: json.RawMessage(`{"version":1,"capability":"video","operations":["text_to_video"],"inputs":{"image":{"min":0,"max":3}}}`)}
	intent, _ := newFixture(nil, nil).Validate(api.SimulationIntent{Capability: "video", Operation: "image_to_video"})
	svc := newFixture([]api.RouteEvaluation{eval("r1", "cm1", 10, 100, true)}, nil)
	result, err := svc.Simulate(context.Background(), model, revision, intent)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProductMatch || result.ErrorCategory != api.AvailabilityIntentUnsupported || result.SelectedRouteID != "" {
		t.Fatalf("unsupported intent = %+v", result)
	}
	empty := newFixture(nil, nil)
	result, err = empty.Simulate(context.Background(), model, revision, intent)
	if err != nil || result.ErrorCategory != api.AvailabilityNoRoute || len(result.Candidates) != 0 {
		t.Fatalf("empty routes = %+v err=%v", result, err)
	}
}

func TestSimulatePropagatesChannelReadFailure(t *testing.T) {
	readErr := errors.New("channel read failed")
	svc := newFixture(nil, readErr)
	intent, _ := svc.Validate(api.SimulationIntent{Capability: "video", Operation: "text_to_video"})
	_, err := svc.Simulate(context.Background(), api.LogicalModel{ID: "m1"}, api.Revision{}, intent)
	if !errors.Is(err, readErr) {
		t.Fatalf("simulate on channel read failure = %v, want propagated error", err)
	}
}

func TestProjectFillsAvailabilityAndErrorCategories(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Code: "v1", Name: "Video 1", Capability: "video",
		Enabled: true, ActiveRevisionID: "r1"}
	base := api.AdminModelView{ID: "m1", Code: "v1", Name: "Video 1", Capability: "video",
		Enabled: true, ActiveRevisionID: "r1"}

	ready := newFixture([]api.RouteEvaluation{eval("r1", "cm1", 10, 100, true)}, nil).Project(context.Background(), model, base)
	if !ready.RouteAvailable || ready.RouteError != "" || ready.CapabilitySourceError != "" ||
		len(ready.Routes) != 1 || ready.Routes[0].RouteID != "r1" ||
		ready.Routes[0].Priority != 10 || ready.Routes[0].Weight != 100 || ready.Routes[0].ChannelEnabled != true {
		t.Fatalf("ready projection = %+v", ready)
	}
	if ready.Code != "v1" || ready.Name != "Video 1" || ready.RevisionSequence != base.RevisionSequence {
		t.Fatalf("existing fields were altered: %+v", ready)
	}

	conflict := newFixture([]api.RouteEvaluation{
		eval("r1", "cm1", 10, 100, false, api.RouteReasonCapabilityConflict),
	}, nil).Project(context.Background(), model, base)
	if conflict.RouteAvailable || conflict.RouteError != api.AvailabilityCapabilityConflict ||
		conflict.CapabilitySourceError != api.AvailabilityCapabilityConflict ||
		!conflict.Routes[0].CapabilityConflict || conflict.Routes[0].Reason != api.RouteReasonCapabilityConflict {
		t.Fatalf("conflict projection = %+v", conflict)
	}

	disabled := newFixture(nil, nil).Project(context.Background(), model, base)
	if disabled.RouteError != api.AvailabilityNoRoute || disabled.RouteAvailable {
		t.Fatalf("no-route projection = %+v", disabled)
	}

	off := model
	off.Enabled = false
	offBase := base
	offBase.Enabled = false
	disabledModel := newFixture([]api.RouteEvaluation{eval("r1", "cm1", 10, 100, true)}, nil).Project(context.Background(), off, offBase)
	if disabledModel.RouteAvailable || disabledModel.RouteError != api.AvailabilityModelDisabled {
		t.Fatalf("disabled model projection = %+v", disabledModel)
	}

	failed := newFixture(nil, api.ErrChannelDirectoryUnavailable).Project(context.Background(), model, base)
	if failed.RouteAvailable || failed.RouteError != api.AvailabilityChannelReadFailed {
		t.Fatalf("channel read failure projection = %+v", failed)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
