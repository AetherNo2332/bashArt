package commands

import (
	"encoding/json"
	"reflect"
	"testing"
)

func testActionPatch(op Operation) Action {
	return Action{
		ID:            "mutation-42",
		Kind:          ActionKindPatch,
		Actor:         "browser",
		CanvasID:      "canvas-1",
		DocumentEpoch: "epoch-1",
		ClientID:      "client-1",
		BaseRevision:  3,
		Ops:           []Operation{op},
	}
}

func TestApplyCarriesIdempotencyKeyAndActionIntent(t *testing.T) {
	baseline := Document{"nodes": []any{map[string]any{"id": "n1", "type": "text"}}, "revision": float64(3)}
	before, err := cloneDocument(baseline)
	if err != nil {
		t.Fatal(err)
	}
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "hello"}})
	effect, err := Apply(action, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if effect.Receipt.OperationID != action.ID || effect.Receipt.Revision != action.BaseRevision+1 {
		t.Fatalf("receipt lost idempotency key/revision: %+v", effect.Receipt)
	}
	if effect.Event == nil || effect.Event.ActionJSON == "" || effect.Event.OperationID != action.ID {
		t.Fatalf("event missing action intent: %+v", effect.Event)
	}
	if effect.Event.EventJSON != effect.Event.ReceiptJSON {
		t.Fatalf("legacy event json must carry receipt: %+v", effect.Event)
	}
	var decoded Action
	if err = json.Unmarshal([]byte(effect.Event.ActionJSON), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ID != action.ID || !reflect.DeepEqual(decoded.Ops, action.Ops) {
		t.Fatalf("ActionJSON lost action fields: %+v", decoded)
	}
	if len(effect.FieldRows) != 1 || effect.FieldRows[0].OperationID != action.ID {
		t.Fatalf("field rows lost operation id: %+v", effect.FieldRows)
	}
	if effect.Notification == nil || effect.Notification.OperationID != action.ID {
		t.Fatalf("notification must reuse operation id: %+v", effect.Notification)
	}
	if !reflect.DeepEqual(baseline, before) {
		t.Fatalf("Apply mutated baseline: %+v", baseline)
	}
}

func TestApplyRejectsMissingIdempotencyKeyAndUnsupportedKind(t *testing.T) {
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "x"}})
	action.ID = ""
	if _, err := Apply(action, Document{}); err == nil {
		t.Fatal("empty action id must fail")
	}
	action.ID = "mutation-42"
	action.Kind = "unknown"
	if _, err := Apply(action, Document{}); err == nil {
		t.Fatal("unknown action kind must fail")
	}
}

func TestApplyInteractionOnlyHasNoDurableEffect(t *testing.T) {
	baseline := Document{"nodes": []any{map[string]any{"id": "n1", "content": "old"}}}
	action := Action{ID: "drag-1", Kind: ActionKindPatch, InteractionOnly: true}
	effect, err := Apply(action, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !effect.InteractionOnly || !effect.IsEmpty() {
		t.Fatalf("interaction-only effect must be an empty durable set: %+v", effect)
	}
	if effect.Event != nil || effect.Notification != nil || len(effect.FieldRows) != 0 || len(effect.VersionBump) != 0 {
		t.Fatalf("interaction-only effect wrote durable fields: %+v", effect)
	}
	projected := Project(baseline, effect)
	if !reflect.DeepEqual(projected, baseline) {
		t.Fatalf("interaction-only projection changed document: %+v", projected)
	}
}

func TestProjectIsPureAndDeterministic(t *testing.T) {
	baseline := Document{"nodes": []any{map[string]any{"id": "n1", "content": "old"}}, "title": "canvas"}
	before, err := cloneDocument(baseline)
	if err != nil {
		t.Fatal(err)
	}
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "new"}})
	effect, err := Apply(action, baseline)
	if err != nil {
		t.Fatal(err)
	}
	first, second := Project(baseline, effect), Project(baseline, effect)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("Project is not deterministic: %+v vs %+v", first, second)
	}
	if !reflect.DeepEqual(baseline, before) {
		t.Fatalf("Project mutated baseline: %+v", baseline)
	}
	nodes, ok := first["nodes"].([]any)
	if !ok || len(nodes) != 1 {
		t.Fatalf("projected nodes invalid: %+v", first["nodes"])
	}
	node, ok := nodes[0].(map[string]any)
	if !ok || node["content"] != "new" {
		t.Fatalf("field row not projected: %+v", nodes[0])
	}
}
