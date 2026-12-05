package fieldsource

import (
	"encoding/json"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestFlattenAndAssembleDocumentLosslessRoundTrip(t *testing.T) {
	raw := `{
		"id": "canvas-1",
		"title": "分镜主画布",
		"viewport": {"x": 120.5, "y": -40, "zoom": 1.25},
		"referenceFieldsVersion": 1,
		"legacyNull": null,
		"emptyMeta": {},
		"nodes": [
			{
				"id": "node-b",
				"type": "image",
				"title": "B",
				"position": {"x": 300, "y": 200},
				"metadata": {
					"content": "赛博朋克雨夜",
					"emptyNested": {},
					"nullableField": null,
					"providerParams": {
						"gpt-4.1": "enabled",
						"a~b.c": 42,
						"": "empty-key"
					},
					"tags": ["night", "neon"]
				}
			},
			{
				"id": "node-a",
				"type": "text",
				"title": "A",
				"metadata": {"content": "第一段"}
			}
		],
		"connections": [
			{"id": "conn-1", "fromNodeId": "node-b", "toNodeId": "node-a"}
		]
	}`
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	existing := map[string]model.CanvasEntity{
		"node:node-a": {CanvasID: "canvas-1", Epoch: "ep-1", EntityKey: "node:node-a", Version: 2, Generation: 1, CommitRevision: 2},
		"node:dead-1": {CanvasID: "canvas-1", Epoch: "ep-1", EntityKey: "node:dead-1", Version: 3, Generation: 2, Deleted: true, CommitRevision: 3},
	}
	entities, fields, err := FlattenDocument("canvas-1", "ep-1", doc, 5, "op-1", time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC), existing)
	if err != nil {
		t.Fatal(err)
	}

	entityMap := make(map[string]model.CanvasEntity, len(entities))
	for _, e := range entities {
		entityMap[e.EntityKey] = e
	}
	if entityMap["node:node-a"].Generation != 1 || entityMap["node:node-a"].Version != 5 {
		t.Fatalf("expected existing active entity to inherit generation=1 and version=5, got %+v", entityMap["node:node-a"])
	}
	if !entityMap["node:dead-1"].Deleted || entityMap["node:dead-1"].Generation != 2 {
		t.Fatalf("expected existing tombstone to remain deleted with generation=2, got %+v", entityMap["node:dead-1"])
	}

	assembled, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	equal, err := JSONEqualDocuments(doc, assembled)
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		origJSON, _ := json.Marshal(doc)
		gotJSON, _ := json.Marshal(assembled)
		t.Fatalf("round-trip mismatch:\nwant=%s\ngot=%s", origJSON, gotJSON)
	}
}

func TestFlattenAndAssemblePreservesEmptyVsAbsentCollections(t *testing.T) {
	emptyDoc := map[string]any{"id": "c-empty", "nodes": []any{}, "connections": []any{}}
	entities, fields, err := FlattenDocument("c-empty", "ep-1", emptyDoc, 1, "op-1", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	assembledEmpty, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	if equal, err := JSONEqualDocuments(emptyDoc, assembledEmpty); err != nil || !equal {
		t.Fatalf("empty collections did not round-trip: %v / %+v", err, assembledEmpty)
	}

	absentDoc := map[string]any{"id": "c-absent", "title": "only title"}
	entities, fields, err = FlattenDocument("c-absent", "ep-1", absentDoc, 1, "op-2", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	assembledAbsent, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasNodes := assembledAbsent["nodes"]; hasNodes {
		t.Fatalf("omitted nodes key unexpectedly appeared: %+v", assembledAbsent)
	}
	if equal, err := JSONEqualDocuments(absentDoc, assembledAbsent); err != nil || !equal {
		t.Fatalf("absent collections did not round-trip: %v / %+v", err, assembledAbsent)
	}
}

func TestAssembleExcludesDeletedEntitiesAndDeletedFields(t *testing.T) {
	entities := []model.CanvasEntity{
		{CanvasID: "c1", Epoch: "ep1", EntityKey: "node:live", Version: 2, Generation: 1, Deleted: false},
		{CanvasID: "c1", Epoch: "ep1", EntityKey: "node:gone", Version: 3, Generation: 1, Deleted: true},
		{CanvasID: "c1", Epoch: "ep1", EntityKey: NodeOrderEntityKey, Version: 3, Generation: 1, Deleted: false},
	}
	fields := []model.CanvasField{
		{EntityKey: "node:live", Path: "id", ValueJSON: `"live"`},
		{EntityKey: "node:live", Path: "metadata.stale", ValueJSON: `"bye"`, Deleted: true},
		{EntityKey: "node:live", Path: "metadata.kept", ValueJSON: `"hi"`},
		{EntityKey: "node:gone", Path: "id", ValueJSON: `"gone"`},
		{EntityKey: NodeOrderEntityKey, Path: "", ValueJSON: `["live"]`},
	}
	doc, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := doc["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("expected 1 live node, got %+v", doc["nodes"])
	}
	node := nodes[0].(map[string]any)
	meta := node["metadata"].(map[string]any)
	if _, exists := meta["stale"]; exists || meta["kept"] != "hi" {
		t.Fatalf("expected soft-deleted field omitted and kept preserved, got %+v", meta)
	}
}

func TestPathSegmentEscapingRoundTrip(t *testing.T) {
	cases := []string{"", "plain", "a.b", "a~b", "a~0.b~1.c", "foo..bar"}
	for _, seg := range cases {
		encoded := EncodePathSegment(seg)
		parts, err := DecodePath(encoded)
		if err != nil || len(parts) != 1 || parts[0] != seg {
			t.Fatalf("segment %q -> %q -> %v (err=%v)", seg, encoded, parts, err)
		}
	}
	if _, err := DecodePath("bad~escape"); err == nil {
		t.Fatal("expected invalid escape error")
	}
}
