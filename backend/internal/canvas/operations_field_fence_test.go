package canvas

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func fieldFenceTestMetadata(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) == 0 {
		t.Fatal("test document has no nodes")
	}
	node, ok := nodes[0].(map[string]any)
	if !ok {
		t.Fatal("test node is not an object")
	}
	metadata, ok := node["metadata"].(map[string]any)
	if !ok {
		t.Fatal("test node has no metadata")
	}
	return metadata
}

func TestApplyCanvasOperationsIDCountersKeepPrefixHighWater(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	project := &model.CanvasProject{ID: "canvas", UserID: "user", Title: "t"}
	seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[],"connections":[],"title":"t","idCounters":{"node":5,"edge":2}}`)
	apply := func(id, before, value string) {
		t.Helper()
		request := CanvasOperationsRequest{MutationID: id, Operations: []CanvasOperation{{
			Type: "set_field", Field: "idCounters",
			BeforeValue: json.RawMessage(before), Value: json.RawMessage(value),
		}}}
		if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	apply("counter-1", `{"node":5,"edge":2}`, `{"node":6,"edge":3}`)
	// Stale baselines and lower values are merged, never written back verbatim.
	apply("counter-2", `{"node":5,"edge":2}`, `{"node":7}`)
	apply("counter-3", `{"node":5,"edge":2}`, `{"node":4,"edge":9}`)
	// A replay with the same mutation ID is a no-op under max merge.
	apply("counter-1", `{"node":5,"edge":2}`, `{"node":6,"edge":3}`)

	project, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Title      string         `json:"title"`
		IDCounters map[string]int `json:"idCounters"`
	}
	if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.IDCounters["node"] != 7 || doc.IDCounters["edge"] != 9 {
		t.Fatalf("idCounters = %v, want node=7 edge=9", doc.IDCounters)
	}
	if doc.Title != "t" {
		t.Fatalf("title changed by idCounters write: %q", doc.Title)
	}
}

func TestApplyCanvasOperationsIDCountersHandlesEmptyAndRejectsMalformed(t *testing.T) {
	t.Run("empty and null contribute nothing", func(t *testing.T) {
		svc := newCanvasOperationTestService(t)
		project := &model.CanvasProject{ID: "canvas", UserID: "user"}
		seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[],"connections":[],"idCounters":{"node":5,"edge":2}}`)
		for id, value := range map[string]string{"empty": `{}`, "null": `null`} {
			request := CanvasOperationsRequest{MutationID: id, Operations: []CanvasOperation{{
				Type: "set_field", Field: "idCounters",
				BeforeValue: json.RawMessage(`{"node":5,"edge":2}`), Value: json.RawMessage(value),
			}}}
			if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
		}
		project, err := svc.repo.CanvasProjectForUser("user", "canvas")
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			IDCounters map[string]int `json:"idCounters"`
		}
		if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.IDCounters["node"] != 5 || doc.IDCounters["edge"] != 2 {
			t.Fatalf("empty/null changed counters: %v", doc.IDCounters)
		}
	})

	for name, value := range map[string]string{
		"non-number": `{"node":"x"}`,
		"nested":     `{"node":{"n":1}}`,
		"array":      `[1,2]`,
		"fraction":   `{"node":1.5}`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := newCanvasOperationTestService(t)
			project := &model.CanvasProject{ID: "canvas", UserID: "user"}
			seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[],"connections":[],"idCounters":{"node":5}}`)
			request := CanvasOperationsRequest{MutationID: "bad-counter", Operations: []CanvasOperation{{
				Type: "set_field", Field: "idCounters",
				BeforeValue: json.RawMessage(`{"node":4}`), Value: json.RawMessage(value),
			}}}
			if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err == nil {
				t.Fatal("malformed idCounters accepted")
			}
			if _, err := svc.repo.CanvasMutationReceiptForUser("user", "canvas", "bad-counter"); err == nil {
				t.Fatal("failed mutation created a receipt")
			}
			project, err := svc.repo.CanvasProjectForUser("user", "canvas")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				IDCounters map[string]int `json:"idCounters"`
			}
			if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
				t.Fatal(err)
			}
			if doc.IDCounters["node"] != 5 {
				t.Fatalf("failed mutation changed counters: %v", doc.IDCounters)
			}
		})
	}
}

func TestApplyCanvasOperationsIDCountersDoesNotRelaxOtherFields(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	project := &model.CanvasProject{ID: "canvas", UserID: "user", Title: "t"}
	seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[],"connections":[],"title":"t","idCounters":{"node":2}}`)
	stale := CanvasOperationsRequest{MutationID: "stale-title", Operations: []CanvasOperation{{
		Type: "set_field", Field: "title",
		BeforeValue: json.RawMessage(`"old"`), Value: json.RawMessage(`"other"`),
	}}}
	if _, err := svc.ApplyUserCanvasOperations("user", "canvas", stale); err == nil {
		t.Fatal("stale title accepted through idCounters merge")
	}
	if _, err := svc.repo.CanvasMutationReceiptForUser("user", "canvas", "stale-title"); err == nil {
		t.Fatal("failed title mutation created a receipt")
	}
	project, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Title      string         `json:"title"`
		IDCounters map[string]int `json:"idCounters"`
	}
	if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Title != "t" || doc.IDCounters["node"] != 2 {
		t.Fatalf("failed batch changed document: %+v", doc)
	}
}

func TestApplyCanvasOperationsArbitratesTaskResultsByTimestamp(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	project := &model.CanvasProject{ID: "canvas", UserID: "user"}
	seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[{"id":"node","metadata":{"taskId":"task-1","taskUpdatedAt":"2026-04-01T00:00:02Z","taskStatus":"running","content":"old","storageKey":"old-key","assetId":"old-asset","richText":{"type":"doc","v":1},"prompt":"authored"}}],"connections":[]}`)
	request := CanvasOperationsRequest{MutationID: "newer-result", Operations: []CanvasOperation{{
		Type: "patch_node", ID: "node",
		Patch: map[string]json.RawMessage{
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:03Z"`),
			"metadata.taskStatus":    json.RawMessage(`"succeeded"`),
			"metadata.content":       json.RawMessage(`"new"`),
			"metadata.storageKey":    json.RawMessage(`"new-key"`),
			"metadata.assetId":       json.RawMessage(`"new-asset"`),
			"metadata.richText":      json.RawMessage(`{"type":"doc","v":2}`),
		},
		Before: map[string]json.RawMessage{
			"metadata.taskId":        json.RawMessage(`"task-1"`),
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:01Z"`),
			"metadata.taskStatus":    json.RawMessage(`"queued"`),
			"metadata.content":       json.RawMessage(`"pending"`),
			"metadata.storageKey":    json.RawMessage(`"pending"`),
			"metadata.assetId":       json.RawMessage(`"pending"`),
			"metadata.richText":      json.RawMessage(`{"type":"doc","v":0}`),
		},
	}}}
	if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err != nil {
		t.Fatalf("newer task result rejected: %v", err)
	}
	project, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
		t.Fatal(err)
	}
	metadata := fieldFenceTestMetadata(t, doc)
	for key, want := range map[string]any{
		"taskUpdatedAt": "2026-04-01T00:00:03Z", "taskStatus": "succeeded",
		"content": "new", "storageKey": "new-key", "assetId": "new-asset", "prompt": "authored",
	} {
		if metadata[key] != want {
			t.Fatalf("metadata[%q] = %v, want %v", key, metadata[key], want)
		}
	}
	richText, ok := metadata["richText"].(map[string]any)
	if !ok || richText["v"] != float64(2) {
		t.Fatalf("richText = %v, want v=2", metadata["richText"])
	}
}

func TestApplyCanvasOperationsTaskArbitrationKeepsStrictBoundaries(t *testing.T) {
	t.Run("stale result keeps strict CAS", func(t *testing.T) {
		svc := newCanvasOperationTestService(t)
		project := &model.CanvasProject{ID: "canvas", UserID: "user"}
		seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[{"id":"node","metadata":{"taskId":"task-1","taskUpdatedAt":"2026-04-01T00:00:03Z","content":"done"}}],"connections":[]}`)
		request := CanvasOperationsRequest{MutationID: "stale-result", Operations: []CanvasOperation{{
			Type: "patch_node", ID: "node",
			Patch:  map[string]json.RawMessage{"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:02Z"`), "metadata.content": json.RawMessage(`"partial"`)},
			Before: map[string]json.RawMessage{"metadata.taskId": json.RawMessage(`"task-1"`), "metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:01Z"`), "metadata.content": json.RawMessage(`"pending"`)},
		}}}
		if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err == nil {
			t.Fatal("stale task result crossed the version fence")
		}
		project, err := svc.repo.CanvasProjectForUser("user", "canvas")
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(mustCanvasServiceTestJSON(t, svc.repo, project)), &doc); err != nil {
			t.Fatal(err)
		}
		if got := fieldFenceTestMetadata(t, doc)["content"]; got != "done" {
			t.Fatalf("stale result overwrote content: %v", got)
		}
	})

	t.Run("rebind stays strict", func(t *testing.T) {
		svc := newCanvasOperationTestService(t)
		project := &model.CanvasProject{ID: "canvas", UserID: "user"}
		seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[{"id":"node","metadata":{"taskId":"task-2","taskUpdatedAt":"2026-04-01T00:00:02Z","content":"done"}}],"connections":[]}`)
		request := CanvasOperationsRequest{MutationID: "rebind-result", Operations: []CanvasOperation{{
			Type: "patch_node", ID: "node",
			Patch: map[string]json.RawMessage{
				"metadata.taskId":        json.RawMessage(`"task-2"`),
				"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:03Z"`),
				"metadata.content":       json.RawMessage(`"other"`),
			},
			Before: map[string]json.RawMessage{
				"metadata.taskId":        json.RawMessage(`"task-1"`),
				"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:01Z"`),
				"metadata.content":       json.RawMessage(`"pending"`),
			},
		}}}
		if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err == nil {
			t.Fatal("task rebind crossed the version fence")
		}
	})

	t.Run("legacy no-fence patch stays strict", func(t *testing.T) {
		svc := newCanvasOperationTestService(t)
		project := &model.CanvasProject{ID: "canvas", UserID: "user"}
		seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[{"id":"node","metadata":{"taskId":"task-1","taskUpdatedAt":"2026-04-01T00:00:02Z","content":"done"}}],"connections":[]}`)
		request := CanvasOperationsRequest{MutationID: "legacy-result", Operations: []CanvasOperation{{
			Type: "patch_node", ID: "node",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"other"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"pending"`)},
		}}}
		if _, err := svc.ApplyUserCanvasOperations("user", "canvas", request); err == nil {
			t.Fatal("legacy no-fence result patch was arbitrated")
		}
	})
}
