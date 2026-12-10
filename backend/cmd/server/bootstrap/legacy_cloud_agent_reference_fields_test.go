package bootstrap

import (
	"testing"
)

func TestCloudAgentReferencePreview(t *testing.T) {
	doc := map[string]any{"referenceFieldsVersion": 1, "nodes": []any{map[string]any{"id": "source", "type": "image"}, map[string]any{"id": "target", "type": "compare", "metadata": map[string]any{}}}, "connections": []any{}}
	ops := []agentCanvasOp{{Type: "update_node", ID: "target", Patch: map[string]any{"inputBindings": []any{map[string]any{"id": "node:source", "nodeId": "source", "mediaType": "image", "role": "reference", "order": float64(0), "resolution": "latest"}}}}}
	if _, err := applyCloudAgentCanvasPlan(doc, ops); err != nil {
		t.Fatal(err)
	}
	if len(creationMaps(doc["connections"])) != 1 {
		t.Fatal("approval preview omitted the declared reference connection")
	}
}

func TestCloudAgentHeadlessReferenceEdit(t *testing.T) {
	s, _, canvas := cloudAgentStoryboardFixture(t)
	rows := createCloudAgentStoryboardForTest(t, s, canvas)
	canvas, _, doc, _ := s.repo.CanvasDocumentMap("user", canvas.ID)
	doc["referenceFieldsVersion"] = 1
	doc["nodes"] = append(creationMaps(doc["nodes"]), map[string]any{"id": "asset", "type": "image", "metadata": map[string]any{}})
	if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, "canvas_edit_storyboard", "headless", map[string]any{"snapshotHash": cloudAgentCanvasHash(doc), "nodeId": "storyboard-1", "rowId": rows[0]["id"], "action": "update", "patch": map[string]any{"assetBindings": []any{map[string]any{"nodeId": "asset", "role": "style", "priority": 80}}}})
	policy, _ := s.Platform().RuntimePolicy()
	if err := func() error {
		_, err := storyboardAdapter().ApplyMutation(s.repo, "user", canvas.ID, call, policy)
		return err
	}(); err != nil {
		t.Fatal(err)
	}
	_, _, after, _ := s.repo.CanvasDocumentMap("user", canvas.ID)
	if len(creationMaps(after["connections"])) != 1 {
		t.Fatal("headless mutation persisted fields without connections")
	}
}
