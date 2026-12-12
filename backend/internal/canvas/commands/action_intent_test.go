package commands

import (
	"encoding/json"
	"testing"
)

func decodeCommitAction(t *testing.T, raw string) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("decode action json: %v (%s)", err, raw)
	}
	return decoded
}

func TestCommitActionIntentCarriesAttributionAndRevision(t *testing.T) {
	req := DocumentCommitRequest{Surface: "frontend", Actor: "browser", ClientID: "client-1"}
	before := Document{"nodes": []any{map[string]any{"id": "n1"}}}
	receipt := Receipt{
		CanvasWatermark: NewCanvasWatermark("canvas-1", "epoch-1", 4, 0),
		OperationID:     "op-1", ActorID: "browser",
		Changes: ChangeSet{
			Entities: []EntityChange{{Key: "node:n1", Value: map[string]any{"id": "n1"}}},
			Fields:   map[string]FieldChange{"title": {Value: "新标题"}},
		},
	}
	raw, err := commitActionIntent(req, before, "op-1", 3, receipt)
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeCommitAction(t, raw)
	for key, want := range map[string]any{
		"id": "op-1", "kind": "set_field", "actor": "browser", "surface": "frontend",
		"canvasId": "canvas-1", "documentEpoch": "epoch-1", "clientId": "client-1",
		"baseRevision": float64(3),
	} {
		if decoded[key] != want {
			t.Fatalf("action json %s = %v, want %v (%s)", key, decoded[key], want, raw)
		}
	}
	versions, ok := decoded["expectedEntityVersions"].(map[string]any)
	if !ok || versions["node:n1"] != float64(3) {
		t.Fatalf("expected entity versions missing: %s", raw)
	}
	ops, ok := decoded["ops"].([]any)
	if !ok || len(ops) != 2 {
		t.Fatalf("ops summary missing: %s", raw)
	}
	first, _ := ops[0].(map[string]any)
	second, _ := ops[1].(map[string]any)
	if first["type"] != "update_node" || first["id"] != "n1" {
		t.Fatalf("entity op summary wrong: %v", first)
	}
	if second["type"] != "set_field" || second["id"] != "project" {
		t.Fatalf("field op summary wrong: %v", second)
	}
}

func TestCommitActionIntentIsCanonicalAndHandlesEmptyFields(t *testing.T) {
	before := Document{"nodes": []any{map[string]any{"id": "b"}, map[string]any{"id": "a"}}}
	receipt := Receipt{CanvasWatermark: NewCanvasWatermark("canvas-1", "epoch-1", 0, 0), Changes: ChangeSet{
		NodeOrder: []string{"b", "a"},
	}}
	first, err := commitActionIntent(DocumentCommitRequest{}, before, "op-2", 7, receipt)
	if err != nil {
		t.Fatal(err)
	}
	second, err := commitActionIntent(DocumentCommitRequest{}, before, "op-2", 7, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("non-canonical output:\n%s\n%s", first, second)
	}
	decoded := decodeCommitAction(t, first)
	if decoded["surface"] != "program" || decoded["actor"] != "browser" {
		t.Fatalf("empty attribution must normalize: %s", first)
	}
	if decoded["kind"] != "order" || decoded["clientId"] != nil {
		t.Fatalf("unexpected kind/client: %s", first)
	}
	empty, err := commitActionIntent(DocumentCommitRequest{}, Document{}, "op-3", 0, Receipt{})
	if err != nil {
		t.Fatal(err)
	}
	decodedEmpty := decodeCommitAction(t, empty)
	for _, key := range []string{"expectedEntityVersions", "ops", "clientId", "documentEpoch"} {
		if _, exists := decodedEmpty[key]; exists {
			t.Fatalf("empty field %q must be omitted: %s", key, empty)
		}
	}
}

func TestCommitActionIntentKindsAndReceiptCoLocation(t *testing.T) {
	empty := Document{}
	withNode := Document{"nodes": []any{map[string]any{"id": "n1"}}}
	receipt := Receipt{CanvasWatermark: NewCanvasWatermark("canvas-1", "", 0, 0), Changes: ChangeSet{Entities: []EntityChange{{Key: "node:n1"}}}}
	cases := []struct {
		name   string
		before Document
		change ChangeSet
		kind   string
	}{
		{"create", empty, receipt.Changes, "create"},
		{"remove", withNode, ChangeSet{Entities: []EntityChange{{Key: "node:n1", Delete: true}}}, "remove"},
		{"order", withNode, ChangeSet{NodeOrder: []string{"n1"}}, "order"},
		{"set_field", withNode, ChangeSet{Fields: map[string]FieldChange{"title": {Value: "x"}}}, "set_field"},
		{"patch", withNode, ChangeSet{}, "patch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copy := receipt
			copy.Changes = tc.change
			raw, err := commitActionIntent(DocumentCommitRequest{}, tc.before, "op-4", 2, copy)
			if err != nil {
				t.Fatal(err)
			}
			decoded := decodeCommitAction(t, raw)
			if decoded["kind"] != tc.kind {
				t.Fatalf("kind = %v, want %s (%s)", decoded["kind"], tc.kind, raw)
			}
			// ActionIntent must stay a plain string so it can share the same
			// CanvasCommandEvent row as EventJSON (Receipt).
			quoted, err := json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			var event ActionEvent
			if err := json.Unmarshal([]byte(`{"eventJson":"receipt","actionJson":`+string(quoted)+`}`), &event); err != nil {
				t.Fatal(err)
			}
			if event.EventJSON != "receipt" || event.ActionJSON != raw {
				t.Fatalf("action/receipt cannot share one event: %+v", event)
			}
		})
	}
}
