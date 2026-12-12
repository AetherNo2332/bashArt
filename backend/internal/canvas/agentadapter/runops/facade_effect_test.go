package runops

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"yingce/backend/internal/agent/checkpointpatch"
)

const facadeEffectBaseline = `{"canvasRead":{"revision":1},"canonical":{"messages":[]}}`

func TestApplyFacadeEffectStagesChangesBeforeEmittingEvents(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{CanvasRead: json.RawMessage(`{"revision":2}`)}
	owned.Event("run-1", "canvas_updated", json.RawMessage(`{"operation":"replace"}`))
	var order []string
	var changes []checkpointpatch.Change
	var events []FacadeEvent
	err := ApplyFacadeEffect(before, before, owned,
		func(staged []checkpointpatch.Change) error {
			order = append(order, "apply")
			changes = staged
			return nil
		},
		func(event FacadeEvent) error {
			order = append(order, "emit:"+event.Kind)
			events = append(events, event)
			return nil
		})
	if err != nil {
		t.Fatalf("apply effect: %v", err)
	}
	if !reflect.DeepEqual(order, []string{"apply", "emit:canvas_updated"}) {
		t.Fatalf("changes must be staged before events: %v", order)
	}
	if len(changes) != 1 || len(changes[0].Path) != 1 || changes[0].Path[0] != "canvasRead" {
		t.Fatalf("expected only the changed command field: %+v", changes)
	}
	if len(events) != 1 || events[0].RunID != "run-1" ||
		string(events[0].Payload) != `{"operation":"replace"}` {
		t.Fatalf("events: %+v", events)
	}
}

func TestApplyFacadeEffectAppliesEmptyChangesWithoutEvents(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{CanvasRead: json.RawMessage(`{"revision":1}`)}
	applied, emitted := 0, 0
	err := ApplyFacadeEffect(before, before, owned,
		func(changes []checkpointpatch.Change) error {
			applied++
			if len(changes) != 0 {
				t.Fatalf("unchanged checkpoint must stage no changes: %+v", changes)
			}
			return nil
		},
		func(FacadeEvent) error {
			emitted++
			return nil
		})
	if err != nil || applied != 1 || emitted != 0 {
		t.Fatalf("applied=%d emitted=%d err=%v", applied, emitted, err)
	}
}

func TestApplyFacadeEffectDoesNotEmitWhenApplyFails(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{CanvasRead: json.RawMessage(`{"revision":2}`)}
	owned.Event("run-1", "canvas_updated", json.RawMessage(`{"operation":"replace"}`))
	sentinel := errors.New("stage failed")
	emitted := 0
	err := ApplyFacadeEffect(before, before, owned,
		func([]checkpointpatch.Change) error { return sentinel },
		func(FacadeEvent) error {
			emitted++
			return nil
		})
	if !errors.Is(err, sentinel) || emitted != 0 {
		t.Fatalf("emitted=%d err=%v", emitted, err)
	}
}

func TestApplyFacadeEffectRejectsCanonicalDriftBeforeApply(t *testing.T) {
	before := json.RawMessage(`{"canonical":{"messages":[]}}`)
	current := json.RawMessage(`{"canonical":{"messages":[{"role":"user"}]}}`)
	applied, emitted := 0, 0
	err := ApplyFacadeEffect(before, current, &FacadeState{},
		func([]checkpointpatch.Change) error {
			applied++
			return nil
		},
		func(FacadeEvent) error {
			emitted++
			return nil
		})
	if !errors.Is(err, checkpointpatch.ErrConflict) || applied != 0 || emitted != 0 {
		t.Fatalf("applied=%d emitted=%d err=%v", applied, emitted, err)
	}
}

func TestApplyFacadeEffectRejectsMalformedEventPayload(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{CanvasRead: json.RawMessage(`{"revision":1}`)}
	owned.Event("run-1", "canvas_updated", json.RawMessage(`{`))
	applied, emitted := 0, 0
	err := ApplyFacadeEffect(before, before, owned,
		func([]checkpointpatch.Change) error {
			applied++
			return nil
		},
		func(FacadeEvent) error {
			emitted++
			return nil
		})
	if err == nil || applied != 0 || emitted != 0 {
		t.Fatalf("applied=%d emitted=%d err=%v", applied, emitted, err)
	}
}

func TestApplyFacadeEffectStopsAtFirstEmitFailure(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{CanvasRead: json.RawMessage(`{"revision":1}`)}
	owned.Event("run-1", "first", json.RawMessage(`{"n":1}`))
	owned.Event("run-1", "second", json.RawMessage(`{"n":2}`))
	sentinel := errors.New("emit failed")
	var emitted []string
	err := ApplyFacadeEffect(before, before, owned,
		func([]checkpointpatch.Change) error { return nil },
		func(event FacadeEvent) error {
			emitted = append(emitted, event.Kind)
			if event.Kind == "first" {
				return sentinel
			}
			return nil
		})
	if !errors.Is(err, sentinel) || !reflect.DeepEqual(emitted, []string{"first"}) {
		t.Fatalf("emitted=%v err=%v", emitted, err)
	}
}

func TestApplyFacadeEffectRequiresPorts(t *testing.T) {
	before := json.RawMessage(facadeEffectBaseline)
	owned := &FacadeState{}
	noApply := func([]checkpointpatch.Change) error { return nil }
	noEmit := func(FacadeEvent) error { return nil }
	cases := map[string]error{
		"nil state": ApplyFacadeEffect(before, before, nil, noApply, noEmit),
		"nil apply": ApplyFacadeEffect(before, before, owned, nil, noEmit),
		"nil emit":  ApplyFacadeEffect(before, before, owned, noApply, nil),
	}
	for name, err := range cases {
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
