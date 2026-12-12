package storyboard

import (
	"errors"
	"testing"
)

func TestValidateRowIDs(t *testing.T) {
	rows := []map[string]any{{"id": "r1"}, {"id": "r2"}}
	if err := ValidateRowIDs(rows, []string{"r1", "r2"}); err != nil {
		t.Fatal(err)
	}
	err := ValidateRowIDs(rows, []string{"r1", "missing", "r1", ""})
	var rowErr *RowIDError
	if !errors.As(err, &rowErr) {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rowErr.Invalid) != 2 || rowErr.Invalid[0] != "missing" || len(rowErr.Duplicate) != 1 || rowErr.Duplicate[0] != "r1" {
		t.Fatalf("unexpected row error: %#v", rowErr)
	}
}

func TestRowStateHelpers(t *testing.T) {
	if !RowLoading(map[string]any{"status": StatusLoading}) || RowLoading(map[string]any{"status": StatusIdle}) {
		t.Fatal("loading state mismatch")
	}
	if !RowLocked(map[string]any{"locked": true}) || RowLocked(map[string]any{"locked": "true"}) {
		t.Fatal("lock state mismatch")
	}
	locked := LockedRows([]map[string]any{{"id": "a", "locked": true}, {"id": "b"}})
	if !locked["a"] || locked["b"] {
		t.Fatalf("locked rows: %#v", locked)
	}
}

func TestRowHasBindings(t *testing.T) {
	doc := map[string]any{"connections": []any{map[string]any{"fromNodeId": "board", "fromHandleId": "row:edge"}}}
	for name, row := range map[string]map[string]any{
		"image":    {"id": "r", "imageNodeId": "node"},
		"video":    {"id": "r", "videoNodeId": "node"},
		"previs":   {"id": "r", "previsSceneId": "scene"},
		"snapshot": {"id": "r", "previsSnapshotUrl": "url"},
		"assets":   {"id": "r", "assetBindings": []any{map[string]any{"nodeId": "a"}}},
		"cast":     {"id": "r", "characters": []any{map[string]any{"characterName": "甲"}}},
		"edge":     {"id": "edge"},
	} {
		if !RowHasBindings(doc, "board", row) {
			t.Fatalf("%s binding not detected", name)
		}
	}
	if RowHasBindings(doc, "board", map[string]any{"id": "clean"}) {
		t.Fatal("clean row reports bindings")
	}
	if RowHasBindings(doc, "other-board", map[string]any{"id": "edge"}) {
		t.Fatal("edge from another board counted")
	}
}

func TestValidateTailRemoval(t *testing.T) {
	doc := map[string]any{}
	rows := []map[string]any{{"id": "r1"}, {"id": "r2"}, {"id": "r3"}}
	if err := ValidateTailRemoval(doc, "board", rows, []string{"r2", "r3"}); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		rows     []map[string]any
		remove   []string
		expected error
	}{
		"not tail":  {rows, []string{"r1"}, ErrProtectedRows},
		"too many":  {rows, []string{"r1", "r2", "r3", "r4"}, ErrProtectedRows},
		"order":     {rows, []string{"r3", "r2"}, ErrProtectedRows},
		"locked":    {[]map[string]any{{"id": "r1"}, {"id": "r2", "locked": true}}, []string{"r2"}, ErrProtectedRows},
		"loading":   {[]map[string]any{{"id": "r1"}, {"id": "r2", "status": StatusLoading}}, []string{"r2"}, ErrProtectedRows},
		"bound":     {[]map[string]any{{"id": "r1"}, {"id": "r2", "imageNodeId": "n"}}, []string{"r2"}, ErrProtectedRows},
		"empty set": {rows, nil, nil},
	} {
		if err := ValidateTailRemoval(doc, "board", tc.rows, tc.remove); err != tc.expected {
			t.Fatalf("%s: got %v want %v", name, err, tc.expected)
		}
	}
}

func TestValidateDirectUpdates(t *testing.T) {
	locked := map[string]bool{"r1": true}
	err := ValidateDirectUpdates([]RowUpdate{{RowID: "r1", Patch: map[string]any{"dialogue": "x"}}}, locked, DirectWriteManagedFields)
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "updates.rowId" || field.Reason != "locked" {
		t.Fatalf("locked update accepted: %v", err)
	}
	err = ValidateDirectUpdates([]RowUpdate{{RowID: "r2", Patch: map[string]any{"assetBindings": []any{}}}}, map[string]bool{}, DirectWriteManagedFields)
	if !errors.As(err, &field) || field.Field != "updates.patch.assetBindings" || field.Reason != "managed_field" {
		t.Fatalf("managed field accepted: %v", err)
	}
	if err := ValidateDirectUpdates([]RowUpdate{{RowID: "r2", Patch: map[string]any{"dialogue": "x"}}}, locked, DirectWriteManagedFields); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSelectedRemoval(t *testing.T) {
	rows := []map[string]any{{"id": "r1", "status": StatusLoading}, {"id": "r2"}}
	if err := ValidateSelectedRemoval(rows, map[string]bool{"r2": true}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSelectedRemoval(rows, map[string]bool{"r1": true}); !errors.Is(err, ErrRowGenerating) {
		t.Fatalf("loading row removal accepted: %v", err)
	}
}
