package commands

import (
	"errors"
	"reflect"
	"testing"
)

func TestActionToCommandPreservesOperationFields(t *testing.T) {
	title := "t"
	content := "c"
	x, y := 1.5, -2.0
	op := Operation{
		Type: "update_node", ID: "n1", NodeType: "text", Title: &title, Content: &content,
		Patch: map[string]any{"content": "next", "nested": map[string]any{"a": 1}},
		X:     &x, Y: &y, FromNodeID: "from", ToNodeID: "to", RowIDs: []string{"r1"},
		TimelineOperations: []TimelineOperation{{Type: "add_clip", ID: "clip", Patch: map[string]any{"start": 1}}},
	}
	action := testActionPatch(op)
	action.BaseRevision = 9
	action.ExpectedEntityVersions = map[string]int64{"node:n1": 4}
	cmd := ActionToCommand(action)
	if cmd.OperationID != action.ID || cmd.BaseRevision != 9 || cmd.Protocol != ProtocolVersion {
		t.Fatalf("command envelope lost action fields: %+v", cmd)
	}
	if !reflect.DeepEqual(cmd.Operations, action.Ops) {
		t.Fatalf("operation translation dropped fields: got %+v want %+v", cmd.Operations, action.Ops)
	}
	if !reflect.DeepEqual(cmd.ExpectedEntityVersions, action.ExpectedEntityVersions) {
		t.Fatalf("CAS versions lost: %+v", cmd.ExpectedEntityVersions)
	}
	cmd.Operations[0].Type = "mutated"
	if action.Ops[0].Type != "update_node" {
		t.Fatal("command translation aliases action ops slice")
	}
}

func TestAssertActionCASRejectsStaleRevisionAndEntity(t *testing.T) {
	action := testActionPatch(Operation{Type: "update_node", ID: "n1"})
	action.ExpectedEntityVersions = map[string]int64{"node:n1": 4}
	if err := AssertActionCAS(action, 3, map[string]int64{"node:n1": 4}); err != nil {
		t.Fatalf("matching CAS failed: %v", err)
	}
	err := AssertActionCAS(action, 2, map[string]int64{"node:n1": 4})
	var failureErr *Error
	if !errors.As(err, &failureErr) || failureErr.Reason != "revision_conflict" {
		t.Fatalf("stale revision must fail with revision_conflict: %v", err)
	}
	err = AssertActionCAS(action, 3, map[string]int64{"node:n1": 5})
	if !errors.As(err, &failureErr) || failureErr.Reason != "entity_version_conflict" || failureErr.Field != "node:n1" {
		t.Fatalf("stale entity must fail with entity_version_conflict: %v", err)
	}
	action.BaseRevision = 3
	action.ExpectedEntityVersions = nil
	if err = AssertActionCAS(action, 0, nil); err != nil {
		t.Fatalf("missing control values must not assert: %v", err)
	}
}

func TestEffectSetEmptyAndMerge(t *testing.T) {
	if !(EffectSet{}).IsEmpty() {
		t.Fatal("zero effect set must be empty")
	}
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "v"}})
	effect, err := Apply(action, Document{})
	if err != nil {
		t.Fatal(err)
	}
	if effect.IsEmpty() {
		t.Fatalf("durable effect must not be empty: %+v", effect)
	}
	other := EffectSet{
		FieldRows:   []FieldRowMutation{{EntityKey: "node:n2", ValueJSON: `"x"`}},
		VersionBump: map[string]int64{"node:n2": 4},
	}
	merged, err := MergeEffects(effect, other)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.FieldRows) != 2 || merged.VersionBump["node:n2"] != 4 {
		t.Fatalf("merge lost rows/versions: %+v", merged)
	}
	if len(effect.FieldRows) != 1 || len(other.FieldRows) != 1 {
		t.Fatal("merge mutated inputs")
	}
	if _, err = MergeEffects(effect, EffectSet{InteractionOnly: true}); err == nil {
		t.Fatal("must reject mixing interaction-only and durable effects")
	}
}
