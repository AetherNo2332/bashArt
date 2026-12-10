package storyboard

import "testing"

func TestAssetRole(t *testing.T) {
	cases := []struct {
		node     map[string]any
		expected string
	}{
		{map[string]any{"type": "image", "metadata": map[string]any{"workflowKind": "character"}}, "character"},
		{map[string]any{"type": "image", "metadata": map[string]any{"assetCategory": "character"}}, "character"},
		{map[string]any{"type": "audio"}, "audio"},
		{map[string]any{"type": "video"}, "motion"},
		{map[string]any{"type": "image", "metadata": map[string]any{"assetCategory": "environment"}}, "environment"},
		{map[string]any{"type": "image", "metadata": map[string]any{"assetCategory": "prop"}}, "prop"},
		{map[string]any{"type": "drawing"}, "style"},
		{map[string]any{"type": "script"}, ""},
	}
	for index, tc := range cases {
		if got := AssetRole(tc.node); got != tc.expected {
			t.Fatalf("case %d: got %q want %q", index, got, tc.expected)
		}
	}
}

func TestBindAsset(t *testing.T) {
	row := map[string]any{}
	if !BindAsset(row, map[string]any{"id": "actor", "type": "image", "metadata": map[string]any{"workflowKind": "character"}}) {
		t.Fatal("character binding not added")
	}
	if BindAsset(row, map[string]any{"id": "actor", "type": "image", "metadata": map[string]any{"workflowKind": "character"}}) {
		t.Fatal("duplicate binding added")
	}
	if BindAsset(row, map[string]any{"id": "script", "type": "script"}) {
		t.Fatal("non-asset node bound")
	}
	bindings := mapsOf(row["assetBindings"])
	if len(bindings) != 1 || bindings[0]["role"] != "character" || bindings[0]["priority"] != 100 {
		t.Fatalf("unexpected bindings: %#v", row["assetBindings"])
	}
}

func TestAssetPriority(t *testing.T) {
	for role, priority := range map[string]int{"character": 100, "environment": 90, "prop": 80, "style": 60, "motion": 70, "audio": 70} {
		if got := AssetPriority(role); got != priority {
			t.Fatalf("%s priority = %d", role, got)
		}
	}
	if AssetPriority("unknown") != 0 {
		t.Fatal("unknown role has priority")
	}
}

func TestAddContextReference(t *testing.T) {
	board := map[string]any{"referenceNodeIds": []any{"a"}}
	AddContextReference(board, "b")
	AddContextReference(board, "b")
	AddContextReference(board, "")
	refs := stringList(board["referenceNodeIds"])
	if len(refs) != 2 || refs[0] != "a" || refs[1] != "b" {
		t.Fatalf("unexpected refs: %#v", refs)
	}
}
