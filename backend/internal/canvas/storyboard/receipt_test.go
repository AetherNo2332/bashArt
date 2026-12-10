package storyboard

import "testing"

func TestChangedFields(t *testing.T) {
	before := map[string]any{"id": "r1", "dialogue": "old", "durationSeconds": float64(5)}
	after := map[string]any{"id": "r2", "dialogue": "old", "durationSeconds": float64(6), "locked": true}
	fields := ChangedFields(before, after, "id")
	if len(fields) != 2 || fields[0] != "durationSeconds" || fields[1] != "locked" {
		t.Fatalf("unexpected fields: %#v", fields)
	}
	if fields := ChangedFields(before, before, "id"); len(fields) != 0 {
		t.Fatalf("identical maps changed: %#v", fields)
	}
}

func TestRowDiff(t *testing.T) {
	before := []map[string]any{{"id": "r1", "shotNumber": float64(1), "dialogue": "old"}, {"id": "r2", "shotNumber": float64(2)}}
	rows := []map[string]any{{"id": "r1", "shotNumber": float64(1), "dialogue": "new"}, {"id": "r3", "shotNumber": float64(3)}}
	changes, created, removed := RowDiff(before, rows)
	if len(changes) != 1 || len(created) != 1 || len(removed) != 1 {
		t.Fatalf("diff: %#v %#v %#v", changes, created, removed)
	}
	if removed[0] != "r2" || created[0].(map[string]any)["rowId"] != "r3" {
		t.Fatalf("unexpected diff: %#v %#v", created, removed)
	}
	fields := changes[0].(map[string]any)["changedFields"].([]string)
	if len(fields) != 1 || fields[0] != "dialogue" {
		t.Fatalf("unexpected changed fields: %#v", fields)
	}
}
