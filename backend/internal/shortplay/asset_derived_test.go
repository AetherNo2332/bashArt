package shortplay

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestNewDerivedAssetRowInheritsParentIdentity(t *testing.T) {
	parent := &model.ShortplayAsset{ID: 1, Kind: AssetCharacter, Name: "林默", AliasesJSON: `["小林"]`, Voice: "低音"}

	row, err := NewDerivedAssetRow("sp-1", 2, 3, parent, UpsertAssetRequest{
		DerivedFrom: 1, VariantName: "战袍", Description: "披甲", Appearance: "黑甲", Locked: true,
	})
	if err != nil {
		t.Fatalf("new derived row: %v", err)
	}
	if row.Kind != AssetCharacter || row.DerivedFrom != 1 || row.VariantName != "战袍" {
		t.Fatalf("row = %+v", row)
	}
	if row.AliasesJSON != "[]" || row.Revision != 1 || row.Position != 3 {
		t.Fatalf("derived defaults = %+v", row)
	}
}

func TestNewDerivedAssetRowRejectsIndependentFields(t *testing.T) {
	parent := &model.ShortplayAsset{ID: 1, Kind: AssetCharacter, Name: "林默"}
	for name, req := range map[string]UpsertAssetRequest{
		"name":       {DerivedFrom: 1, VariantName: "战袍", Name: "另一个名字"},
		"aliases":    {DerivedFrom: 1, VariantName: "战袍", Aliases: []string{"别名"}},
		"voice":      {DerivedFrom: 1, VariantName: "战袍", Voice: "高音"},
		"other kind": {DerivedFrom: 1, VariantName: "战袍", Kind: AssetProp},
	} {
		if _, err := NewDerivedAssetRow("sp-1", 2, 1, parent, req); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
}

func TestValidateDerivedParentRequiresBaseCharacter(t *testing.T) {
	cases := []*model.ShortplayAsset{
		nil,
		{ID: 1, Kind: AssetProp},
		{ID: 1, Kind: AssetCharacter, DerivedFrom: 2},
	}
	for _, parent := range cases {
		if err := ValidateDerivedParent(parent); err == nil {
			t.Fatalf("parent %+v must be rejected", parent)
		}
	}
}

func TestApplyDerivedAssetWriteProtectsIdentity(t *testing.T) {
	existing := model.ShortplayAsset{ID: 2, Kind: AssetCharacter, DerivedFrom: 1, VariantName: "战袍", Revision: 4}
	parent := &model.ShortplayAsset{ID: 1, Kind: AssetCharacter, Name: "林默"}

	row, err := ApplyDerivedAssetWrite(existing, parent, UpsertAssetRequest{Description: "新设定", Locked: true})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if row.Description != "新设定" || !row.Locked || row.VariantName != "战袍" {
		t.Fatalf("row = %+v", row)
	}
	if _, err := ApplyDerivedAssetWrite(existing, parent, UpsertAssetRequest{DerivedFrom: 9}); err == nil {
		t.Fatal("reparent must be rejected")
	}
}

func TestVariantNameAvailableRejectsDuplicate(t *testing.T) {
	siblings := []model.ShortplayAsset{
		{ID: 2, DerivedFrom: 1, VariantName: "战袍"},
		{ID: 3, DerivedFrom: 1, VariantName: "便装"},
	}
	if err := VariantNameAvailable(siblings, " 战袍 ", 0); err == nil || !strings.Contains(err.Error(), "战袍") {
		t.Fatalf("duplicate must fail with variant name, got %v", err)
	}
	if err := VariantNameAvailable(siblings, "战袍", 2); err != nil {
		t.Fatalf("self must be skipped: %v", err)
	}
	if err := VariantNameAvailable(siblings, "礼服", 0); err != nil {
		t.Fatalf("new variant must pass: %v", err)
	}
}

func TestResolveAssetRowsMergesDerivedDisplay(t *testing.T) {
	rows := []model.ShortplayAsset{
		{ID: 1, Kind: AssetCharacter, Name: "林默", Voice: "低音"},
		{ID: 2, Kind: AssetCharacter, DerivedFrom: 1, VariantName: "战袍"},
	}
	resolved := ResolveAssetRows(rows)
	if len(resolved) != 2 || resolved[1].Name != "林默-战袍" || resolved[1].Voice != "低音" {
		t.Fatalf("resolved = %+v", resolved)
	}
}
