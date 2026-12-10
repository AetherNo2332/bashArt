package storyboard

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestLegacyStringValuesKeepTrimmedNames(t *testing.T) {
	for _, tc := range []struct {
		input any
		want  string
	}{{nil, ""}, {" <nil> ", ""}, {"  hero\n", "hero"}, {42, "42"}} {
		if got := stringValue(tc.input); got != tc.want {
			t.Fatalf("stringValue(%#v) = %q, want %q", tc.input, got, tc.want)
		}
	}
	adapter, err := New(testHost())
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"nodes": []any{map[string]any{
		"id": "hero", "title": "  Hero  ",
		"metadata": map[string]any{"characterName": "  Lead  "},
	}}}
	for _, name := range []string{"Hero", "Lead"} {
		ids, err := adapter.ResolveBusinessReferences(doc, []string{name})
		if err != nil || len(ids) != 1 || ids[0] != "hero" {
			t.Fatalf("legacy name %q: %v %v", name, ids, err)
		}
	}
}

func TestRevisionTracksWhitespaceWrappedResourceKey(t *testing.T) {
	repo, db := testRepositoryWithDB(t)
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{ID: "reference", UserID: "owner", Status: model.ResourceStatusReady, Size: 10}
	if err := repo.CreateResource(resource); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"nodes": []any{
		map[string]any{"id": "board", "type": "script", "metadata": map[string]any{"storyboard": map[string]any{
			"rows": []any{}, "referenceNodeIds": []any{"image"},
		}}},
		map[string]any{"id": "image", "type": "image", "metadata": map[string]any{"storageKey": "  resource:reference\n"}},
	}}
	adapter, err := New(testHost())
	if err != nil {
		t.Fatal(err)
	}
	before, err := adapter.Revision(repo, "owner", "board-canvas", doc, "board")
	if err != nil {
		t.Fatal(err)
	}
	resource.Size = 20
	if err := db.Save(resource).Error; err != nil {
		t.Fatal(err)
	}
	after, err := adapter.Revision(repo, "owner", "board-canvas", doc, "board")
	if err != nil || before == after {
		t.Fatalf("resource dependency change was lost: before=%s after=%s err=%v", before, after, err)
	}
}
