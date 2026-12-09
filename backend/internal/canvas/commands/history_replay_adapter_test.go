package commands

import (
	"bytes"
	"encoding/json"
	"testing"

	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/model"
)

func TestReplaySnapshotBaselineAssemblesAndReplaysActions(t *testing.T) {
	baseline := snapshots.CanvasSnapshotBaseline{
		Revision: 1,
		Entities: []model.CanvasEntity{
			{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "node:n1"},
			{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "project:revision"},
		},
		Fields: []model.CanvasField{
			{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "node:n1", Path: "id", ValueJSON: `"n1"`},
			{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "node:n1", Path: "content", ValueJSON: `"v0"`},
			{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "project:revision", Path: "", ValueJSON: `1`},
		},
	}
	action := testActionPatch(Operation{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "v1"}})
	encoded, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	events := []ActionEvent{
		{OperationID: "legacy", EventJSON: `{"receipt":true}`}, // P1 U1: empty ActionJSON is skipped
		{OperationID: action.ID, ActionJSON: string(encoded)},
	}
	raw, err := ReplaySnapshotBaseline(baseline, events)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) != 1 {
		t.Fatalf("replay lost assembled baseline: %s", raw)
	}
	node, _ := nodes[0].(map[string]any)
	if node["content"] != "v1" || node["id"] != "n1" {
		t.Fatalf("action replay did not land on baseline: %s", raw)
	}
	if doc["revision"] != float64(1) {
		t.Fatalf("baseline revision control key was not preserved: %s", raw)
	}
	if !bytes.Contains(raw, []byte("v1")) {
		t.Fatalf("unexpected replay document: %s", raw)
	}
	if baseline.Fields[1].ValueJSON != `"v0"` {
		t.Fatal("ReplaySnapshotBaseline mutated the stored baseline")
	}
}

func TestReplaySnapshotBaselineDegradesToAssembledBaselineWithoutActions(t *testing.T) {
	baseline := snapshots.CanvasSnapshotBaseline{
		Revision: 2,
		Entities: []model.CanvasEntity{{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "project:title"}},
		Fields:   []model.CanvasField{{CanvasID: "c1", Epoch: "snapshot-baseline", EntityKey: "project:title", Path: "", ValueJSON: `"历史标题"`}},
	}
	raw, err := ReplaySnapshotBaseline(baseline, []ActionEvent{{OperationID: "legacy", EventJSON: `{"receipt":true}`}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("历史标题")) {
		t.Fatalf("legacy action event must not replace the assembled baseline: %s", raw)
	}
}
