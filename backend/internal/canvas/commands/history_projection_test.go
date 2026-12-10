package commands

import (
	"encoding/json"
	"reflect"
	"testing"

	"yingce/backend/internal/model"
)

func TestProjectFromAssemblyReplaysFieldRowsOnAssembledBaseline(t *testing.T) {
	entities := []model.CanvasEntity{{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1"}}
	fields := []model.CanvasField{
		{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1", Path: "id", ValueJSON: `"n1"`},
		{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1", Path: "type", ValueJSON: `"text"`},
	}
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "replayed"}})
	effect, err := Apply(action, Document{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ProjectFromAssembly(entities, fields, []EffectSet{effect})
	if err != nil {
		t.Fatal(err)
	}
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) != 1 {
		t.Fatalf("assembled baseline lost nodes: %+v", doc)
	}
	node, ok := nodes[0].(map[string]any)
	if !ok || node["content"] != "replayed" || node["type"] != "text" {
		t.Fatalf("effect not projected onto assembled baseline: %+v", nodes[0])
	}
	if fields[0].ValueJSON != `"n1"` || fields[1].Path != "type" {
		t.Fatal("ProjectFromAssembly mutated field rows")
	}
}

func TestProjectHistoryReplaysActionJSONAndSkipsLegacyRows(t *testing.T) {
	baseline := Document{"nodes": []any{map[string]any{"id": "n1", "content": "v0"}}}
	before, err := cloneDocument(baseline)
	if err != nil {
		t.Fatal(err)
	}
	events := make([]ActionEvent, 0, 3)
	for _, value := range []string{"v1", "v2"} {
		action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": value}})
		encoded, err := json.Marshal(action)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, ActionEvent{OperationID: action.ID, ActionJSON: string(encoded)})
	}
	events = append(events, ActionEvent{OperationID: "legacy", EventJSON: `{"receipt":true}`})
	doc, err := ProjectHistory(baseline, events)
	if err != nil {
		t.Fatal(err)
	}
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) != 1 {
		t.Fatalf("replay produced invalid nodes: %+v", doc)
	}
	node, ok := nodes[0].(map[string]any)
	if !ok || node["content"] != "v2" {
		t.Fatalf("replay stopped at wrong revision: %+v", nodes[0])
	}
	if !reflect.DeepEqual(baseline, before) {
		t.Fatalf("ProjectHistory mutated baseline: %+v", baseline)
	}
}

func TestProjectStrictRejectsMalformedFieldValue(t *testing.T) {
	baseline := Document{"nodes": []any{map[string]any{"id": "n1"}}}
	effect := EffectSet{FieldRows: []FieldRowMutation{{
		EntityKey: "node:n1", Path: "content", ValueJSON: "{invalid",
	}}}
	if _, err := ProjectStrict(baseline, effect); err == nil {
		t.Fatal("malformed field row must fail in strict projection")
	}
}
