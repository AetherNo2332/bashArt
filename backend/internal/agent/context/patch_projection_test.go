package context

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/agent/checkpointpatch"
)

type applyChangesNested struct {
	Value string `json:"value"`
}

type applyChangesTarget struct {
	Local  string              `json:"-"`
	Title  string              `json:"title"`
	Count  int                 `json:"count"`
	Nested *applyChangesNested `json:"nested,omitempty"`
	Plain  string
}

func TestApplyChangesCopiesAndProjectsTouchedFields(t *testing.T) {
	nested := &applyChangesNested{Value: "old"}
	state := applyChangesTarget{Title: "old", Count: 2, Nested: nested, Local: "process", Plain: "local"}
	next, err := ApplyChanges(state, json.RawMessage(`{"title":"new","count":9,"nested":null}`), []checkpointpatch.Change{
		{Path: []string{"title"}},
		{Path: []string{"count"}},
		{Path: []string{"nested"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Title != "new" || next.Count != 9 || next.Nested != nil {
		t.Fatalf("projected state = %+v", next)
	}
	if next.Local != "process" || next.Plain != "local" {
		t.Fatalf("process-local fields changed: %+v", next)
	}
	if state.Title != "old" || state.Count != 2 || state.Nested != nested {
		t.Fatalf("input state mutated: %+v", state)
	}
}

func TestApplyChangesZeroesAbsentTouchedField(t *testing.T) {
	nested := &applyChangesNested{Value: "keep"}
	state := applyChangesTarget{Title: "old", Count: 5, Nested: nested}
	next, err := ApplyChanges(state, json.RawMessage(`{"count":7}`), []checkpointpatch.Change{
		{Path: []string{"title"}},
		{Path: []string{"count"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Title != "" || next.Count != 7 {
		t.Fatalf("projected state = %+v", next)
	}
	if next.Nested != nested {
		t.Fatalf("untouched field changed: %+v", next)
	}
}

func TestApplyChangesRejectsUnsupportedField(t *testing.T) {
	_, err := ApplyChanges(applyChangesTarget{}, json.RawMessage(`{}`), []checkpointpatch.Change{
		{Path: []string{"missing"}},
	})
	if err == nil {
		t.Fatal("expected an unsupported field error")
	}
}

func TestApplyChangesRejectsFieldDecodeFailure(t *testing.T) {
	_, err := ApplyChanges(applyChangesTarget{}, json.RawMessage(`{"count":"not-a-number"}`), []checkpointpatch.Change{
		{Path: []string{"count"}},
	})
	if err == nil {
		t.Fatal("expected a field decode error")
	}
}
