package fieldsource

import (
	"reflect"
	"testing"

	"yingce/backend/internal/model"
)

func assembleTestEntity(key string, deleted bool) model.CanvasEntity {
	return model.CanvasEntity{CanvasID: "c1", Epoch: "ep1", EntityKey: key, Deleted: deleted}
}

func assembleTestField(key, path, valueJSON string) model.CanvasField {
	return model.CanvasField{CanvasID: "c1", Epoch: "ep1", EntityKey: key, Path: path, ValueJSON: valueJSON}
}

func assembleTestConnectionIDs(t *testing.T, doc map[string]any) []string {
	t.Helper()
	raw, ok := doc["connections"].([]any)
	if !ok {
		t.Fatalf("connections is %T, want []any: %+v", doc["connections"], doc["connections"])
	}
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		obj, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("connection item is %T, want map[string]any", item)
		}
		id, _ := obj["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

func TestAssembleDocumentKeepsConnectionsWithBothEndpoints(t *testing.T) {
	entities := []model.CanvasEntity{
		assembleTestEntity(NodeEntityPrefix+"a", false),
		assembleTestEntity(NodeEntityPrefix+"b", false),
		assembleTestEntity(ConnectionEntityPrefix+"c1", false),
		assembleTestEntity(ConnectionEntityPrefix+"c2", false),
		assembleTestEntity(NodeOrderEntityKey, false),
		assembleTestEntity(ConnectionOrderEntityKey, false),
	}
	fields := []model.CanvasField{
		assembleTestField(NodeEntityPrefix+"a", "id", `"a"`),
		assembleTestField(NodeEntityPrefix+"b", "id", `"b"`),
		assembleTestField(NodeOrderEntityKey, "", `["a","b"]`),
		assembleTestField(ConnectionEntityPrefix+"c1", "id", `"c1"`),
		assembleTestField(ConnectionEntityPrefix+"c1", "fromNodeId", `"b"`),
		assembleTestField(ConnectionEntityPrefix+"c1", "toNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "id", `"c2"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "fromNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "toNodeId", `"b"`),
		assembleTestField(ConnectionOrderEntityKey, "", `["c2","c1"]`),
	}
	doc, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"c2", "c1"}
	if got := assembleTestConnectionIDs(t, doc); !reflect.DeepEqual(got, want) {
		t.Fatalf("connections = %v, want %v", got, want)
	}
}

func TestAssembleDocumentFiltersDanglingEndpointsWithoutReordering(t *testing.T) {
	entities := []model.CanvasEntity{
		assembleTestEntity(NodeEntityPrefix+"a", false),
		assembleTestEntity(NodeEntityPrefix+"b", false),
		assembleTestEntity(NodeEntityPrefix+"c", false),
		assembleTestEntity(NodeOrderEntityKey, false),
		assembleTestEntity(ConnectionOrderEntityKey, false),
	}
	fields := []model.CanvasField{
		assembleTestField(NodeEntityPrefix+"a", "id", `"a"`),
		assembleTestField(NodeEntityPrefix+"b", "id", `"b"`),
		assembleTestField(NodeEntityPrefix+"c", "id", `"c"`),
		assembleTestField(NodeOrderEntityKey, "", `["a","b","c"]`),
		assembleTestField(ConnectionEntityPrefix+"c3", "id", `"c3"`),
		assembleTestField(ConnectionEntityPrefix+"c3", "fromNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"c3", "toNodeId", `"b"`),
		assembleTestField(ConnectionEntityPrefix+"c1", "id", `"c1"`),
		assembleTestField(ConnectionEntityPrefix+"c1", "fromNodeId", `"b"`),
		assembleTestField(ConnectionEntityPrefix+"c1", "toNodeId", `"c"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "id", `"c2"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "fromNodeId", `"b"`),
		assembleTestField(ConnectionEntityPrefix+"c2", "toNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"badFrom", "id", `"badFrom"`),
		assembleTestField(ConnectionEntityPrefix+"badFrom", "fromNodeId", `"ghost"`),
		assembleTestField(ConnectionEntityPrefix+"badFrom", "toNodeId", `"c"`),
		assembleTestField(ConnectionEntityPrefix+"badTo", "id", `"badTo"`),
		assembleTestField(ConnectionEntityPrefix+"badTo", "fromNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"badTo", "toNodeId", `"ghost"`),
		assembleTestField(ConnectionEntityPrefix+"badBoth", "id", `"badBoth"`),
		assembleTestField(ConnectionEntityPrefix+"badBoth", "fromNodeId", `"ghost"`),
		assembleTestField(ConnectionEntityPrefix+"badBoth", "toNodeId", `"ghost"`),
		// Dangling ids are interleaved with live ones; survivors must keep this relative order.
		assembleTestField(ConnectionOrderEntityKey, "", `["badFrom","c3","badTo","c1","badBoth"]`),
	}
	doc, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	// c2 has no order entry, so buildOrderedCollection appends it after ordered survivors.
	want := []string{"c3", "c1", "c2"}
	if got := assembleTestConnectionIDs(t, doc); !reflect.DeepEqual(got, want) {
		t.Fatalf("connections = %v, want %v", got, want)
	}
}

func TestAssembleDocumentFiltersEdgesToSoftDeletedNode(t *testing.T) {
	// AssembleDocument drops entity tombstones at assemble.go:68-79, so a
	// soft-deleted node is absent from nodeItems and its edges are dangling.
	entities := []model.CanvasEntity{
		assembleTestEntity(NodeEntityPrefix+"a", false),
		assembleTestEntity(NodeEntityPrefix+"gone", true),
		assembleTestEntity(NodeOrderEntityKey, false),
		assembleTestEntity(ConnectionOrderEntityKey, false),
	}
	fields := []model.CanvasField{
		assembleTestField(NodeEntityPrefix+"a", "id", `"a"`),
		assembleTestField(NodeEntityPrefix+"gone", "id", `"gone"`),
		assembleTestField(NodeOrderEntityKey, "", `["a","gone"]`),
		assembleTestField(ConnectionEntityPrefix+"e1", "id", `"e1"`),
		assembleTestField(ConnectionEntityPrefix+"e1", "fromNodeId", `"a"`),
		assembleTestField(ConnectionEntityPrefix+"e1", "toNodeId", `"gone"`),
		assembleTestField(ConnectionEntityPrefix+"e2", "id", `"e2"`),
		assembleTestField(ConnectionEntityPrefix+"e2", "fromNodeId", `"gone"`),
		assembleTestField(ConnectionEntityPrefix+"e2", "toNodeId", `"a"`),
		assembleTestField(ConnectionOrderEntityKey, "", `["e1","e2"]`),
	}
	doc, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	if got := assembleTestConnectionIDs(t, doc); len(got) != 0 {
		t.Fatalf("connections = %v, want none", got)
	}
}

func TestAssembleDocumentKeepsEdgesToViewHiddenNode(t *testing.T) {
	// Collapsed-frame / batch-child hiding is derived view state: those nodes
	// remain in merged.nodes (canvas-sync-rebase.ts:93,99) and are valid ids.
	entities := []model.CanvasEntity{
		assembleTestEntity(NodeEntityPrefix+"frame", false),
		assembleTestEntity(NodeEntityPrefix+"child", false),
		assembleTestEntity(NodeEntityPrefix+"a", false),
		assembleTestEntity(NodeOrderEntityKey, false),
		assembleTestEntity(ConnectionOrderEntityKey, false),
	}
	fields := []model.CanvasField{
		assembleTestField(NodeEntityPrefix+"frame", "id", `"frame"`),
		assembleTestField(NodeEntityPrefix+"frame", "type", `"frame"`),
		assembleTestField(NodeEntityPrefix+"frame", "metadata.frame.collapsed", `true`),
		assembleTestField(NodeEntityPrefix+"child", "id", `"child"`),
		assembleTestField(NodeEntityPrefix+"child", "parentId", `"frame"`),
		assembleTestField(NodeEntityPrefix+"a", "id", `"a"`),
		assembleTestField(NodeOrderEntityKey, "", `["frame","child","a"]`),
		assembleTestField(ConnectionEntityPrefix+"e1", "id", `"e1"`),
		assembleTestField(ConnectionEntityPrefix+"e1", "fromNodeId", `"child"`),
		assembleTestField(ConnectionEntityPrefix+"e1", "toNodeId", `"a"`),
		assembleTestField(ConnectionOrderEntityKey, "", `["e1"]`),
	}
	doc, err := AssembleDocument(entities, fields)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"e1"}
	if got := assembleTestConnectionIDs(t, doc); !reflect.DeepEqual(got, want) {
		t.Fatalf("connections = %v, want %v", got, want)
	}
}
