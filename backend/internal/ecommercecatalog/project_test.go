package ecommercecatalog

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestValidateActivePlanRejectsInlineHistory(t *testing.T) {
	plan := &model.EcommercePlan{PreviousImages: []model.EcommercePlanTask{{ID: "old"}}}
	if err := ValidateActivePlan(plan); !errors.Is(err, ErrPlanInlineHistory) {
		t.Fatalf("want ErrPlanInlineHistory, got %v", err)
	}
}

func TestValidateActivePlanRequiresUniqueImageIDs(t *testing.T) {
	for name, plan := range map[string]*model.EcommercePlan{
		"empty":     {Images: []model.EcommercePlanTask{{ID: ""}}},
		"duplicate": {Images: []model.EcommercePlanTask{{ID: "image-1"}, {ID: "image-1"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateActivePlan(plan); !errors.Is(err, ErrPlanImageID) {
				t.Fatalf("want ErrPlanImageID, got %v", err)
			}
		})
	}
	if err := ValidateActivePlan(nil); err != nil {
		t.Fatalf("nil plan: %v", err)
	}
}

func TestActivePlanJSONDropsHistory(t *testing.T) {
	raw, _ := json.Marshal(model.EcommercePlan{
		ProductSummary: "sofa",
		Images:         []model.EcommercePlanTask{{ID: "image-1"}},
		PreviousImages: []model.EcommercePlanTask{{ID: "old"}},
	})
	got := ActivePlanJSON(string(raw))
	var plan model.EcommercePlan
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.PreviousImages) != 0 || len(plan.Images) != 1 {
		t.Fatalf("history not dropped: %+v", plan)
	}
}

func TestReferenceRolesAndLayoutSources(t *testing.T) {
	if !ValidReferenceRole("primary") || ValidReferenceRole("unknown") {
		t.Fatal("role validation drift")
	}
	draft := Draft{
		References: []Reference{
			{ResourceID: "product", Role: "primary"},
			{ResourceID: "style", Role: "style"},
			{ResourceID: "logo", Role: "logo"},
		},
	}
	sources := LayoutSources(draft)
	if len(sources) != 1 || sources[0].ResourceID != "style" {
		t.Fatalf("layout sources = %+v", sources)
	}
	separated := draft
	separated.LayoutReferences = []Reference{{ResourceID: "competitor", Role: "competitor"}}
	if got := LayoutSources(separated); len(got) != 1 || got[0].ResourceID != "competitor" {
		t.Fatalf("separated layout sources = %+v", got)
	}
}

func TestValidateCreativeOptions(t *testing.T) {
	if err := ValidateCreativeOptions(nil); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCreativeOptions(&CreativeOptions{TextMode: "none", CopyTone: "brand"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCreativeOptions(&CreativeOptions{TextMode: "invalid"}); err == nil {
		t.Fatal("invalid text mode accepted")
	}
}

func TestNormalizeProjectName(t *testing.T) {
	cases := []struct {
		name, product, want string
		ok                  bool
	}{
		{"  ", " 奶瓶 ", "奶瓶", true},
		{"", "", "未命名商品", true},
		{strings.Repeat("a", 161), "", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeProjectName(tc.name, tc.product)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeProjectName(%q, %q) = %q, %v; want %q, %v", tc.name, tc.product, got, ok, tc.want, tc.ok)
		}
	}
}
