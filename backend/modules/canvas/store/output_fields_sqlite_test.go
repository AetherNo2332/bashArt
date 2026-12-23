package store

import (
	"context"
	"encoding/json"
	"testing"
)

// TestCanvasStore_OutputFieldRows_LiveNodesOnLiveCanvases exercises the SQL
// half of the delete-arbitration reference projection on a real SQLite store:
// only fields at the requested path on non-deleted nodes of non-deleted
// canvases are returned, across owner scopes, in a deterministic order.
func TestCanvasStore_OutputFieldRows_LiveNodesOnLiveCanvases(t *testing.T) {
	s := mustTestStore(t)
	ctx := context.Background()
	seedCanvas(t, s, "alice", "c1", 1)
	seedCanvas(t, s, "bob", "c2", 1)
	if _, err := s.db.Exec(ctx, `INSERT INTO canvas_canvases (owner_scope, canvas_id, revision, deleted_at)
VALUES (?, ?, ?, ?)`, "alice", "c3", 1, "2026-12-21T00:00:00Z"); err != nil {
		t.Fatalf("seed deleted canvas: %v", err)
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO canvas_nodes (owner_scope, canvas_id, node_id, node_type, version, deleted) VALUES
 ('alice', 'c1', 'n-live', 'image', 1, 0),
 ('alice', 'c1', 'n-deleted', 'image', 1, 1),
 ('bob', 'c2', 'n-video', 'video', 1, 0),
 ('alice', 'c3', 'n-in-deleted-canvas', 'image', 1, 0)`); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO canvas_fields (owner_scope, canvas_id, node_id, path, value_json, version) VALUES
 ('alice', 'c1', 'n-live', 'runtime.outputs', ?, 1),
 ('alice', 'c1', 'n-live', 'content.prompt', ?, 1),
 ('alice', 'c1', 'n-deleted', 'runtime.outputs', ?, 1),
 ('bob', 'c2', 'n-video', 'runtime.outputs', ?, 1),
 ('alice', 'c3', 'n-in-deleted-canvas', 'runtime.outputs', ?, 1)`,
		`[{"id":"o1","assetId":"res-live","version":1}]`,
		`"a prompt, not an output row"`,
		`[{"id":"o2","assetId":"res-deleted-node","version":1}]`,
		`[{"id":"o3","assetId":"res-video","version":1}]`,
		`[{"id":"o4","assetId":"res-deleted-canvas","version":1}]`,
	); err != nil {
		t.Fatalf("seed fields: %v", err)
	}
	rows, err := s.OutputFieldRows(ctx, "runtime.outputs")
	if err != nil {
		t.Fatalf("OutputFieldRows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("OutputFieldRows returned %d rows, want 2 live rows: %+v", len(rows), rows)
	}
	if rows[0].NodeType != "image" || rows[1].NodeType != "video" {
		t.Fatalf("row node types = %q, %q; want image, video (owner/canvas order)", rows[0].NodeType, rows[1].NodeType)
	}
	var first, second []map[string]any
	if err := json.Unmarshal(rows[0].Value, &first); err != nil {
		t.Fatalf("decode first outputs: %v", err)
	}
	if err := json.Unmarshal(rows[1].Value, &second); err != nil {
		t.Fatalf("decode second outputs: %v", err)
	}
	if len(first) != 1 || first[0]["assetId"] != "res-live" || len(second) != 1 || second[0]["assetId"] != "res-video" {
		t.Fatalf("live outputs = %+v / %+v", first, second)
	}
	if _, err := s.OutputFieldRows(ctx, ""); err == nil {
		t.Fatal("OutputFieldRows with an empty path must fail closed")
	}
}
