package drama

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestLooksForCharacterExcludesBaseAndOtherKinds(t *testing.T) {
	casts := []model.DramaCast{
		{ID: "hero", Kind: "character"},
		{ID: "day", Kind: "character", ParentID: "hero", LookName: "白天"},
		{ID: "night", Kind: "character", ParentID: "hero", LookName: "夜行"},
		{ID: "sword", Kind: "prop", ParentID: "hero"},
		{ID: "other-look", Kind: "character", ParentID: "villain", LookName: "黑衣"},
	}
	looks := LooksForCharacter(casts, "hero")
	if len(looks) != 2 || looks[0].ID != "day" || looks[1].ID != "night" {
		t.Fatalf("looks = %+v", looks)
	}
}

func TestResolveShotLookExplicitBaseAndDefault(t *testing.T) {
	character := model.DramaCast{ID: "hero"}
	looks := []model.DramaCast{{ID: "night", ParentID: "hero", LookName: "夜行", LookFromChapter: 1, LookToChapter: 10}}
	for _, name := range []string{"基础造型", "默认造型", "初始造型"} {
		if got := ResolveShotLook(character, looks, name, []int{2}); got != "" {
			t.Fatalf("explicit base look %q must resolve to the character, got %q", name, got)
		}
	}
	if got := ResolveShotLook(character, looks, "夜行", []int{2}); got != "night" {
		t.Fatalf("named look = %q, want night", got)
	}
	if got := ResolveShotLook(character, looks, "", []int{2}); got != "night" {
		t.Fatalf("default look = %q, want night", got)
	}
	if got := ResolveShotLook(character, looks, "", []int{30}); got != "" {
		t.Fatalf("look outside its chapter range = %q, want the character", got)
	}
	if got := ResolveShotLook(character, nil, "", []int{1}); got != "" {
		t.Fatalf("character without looks = %q, want the character", got)
	}
}
