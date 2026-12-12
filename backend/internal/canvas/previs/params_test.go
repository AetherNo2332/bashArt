package previs

import (
	"math"
	"strings"
	"testing"
)

func TestNormalizeParamsDefaultsAndMerge(t *testing.T) {
	params, err := NormalizeParams("building", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if params["floors"] != float64(6) || params["style"] != "modern" || params["roof"] != "flat" {
		t.Fatalf("unexpected defaults: %#v", params)
	}
	merged, err := NormalizeParams("building", params, map[string]any{"floors": float64(12), "style": "glass"})
	if err != nil {
		t.Fatal(err)
	}
	if merged["floors"] != float64(12) || merged["style"] != "glass" || merged["width"] != float64(14) {
		t.Fatalf("unexpected merge: %#v", merged)
	}
}

func TestNormalizeParamsRejectsInvalidInput(t *testing.T) {
	for name, patch := range map[string]map[string]any{
		"unknown key":   {"basement": float64(1)},
		"out of range":  {"floors": float64(1000)},
		"string number": {"floors": "12"},
		"bad enum":      {"style": "gothic"},
		"nan":           {"width": math.NaN()},
	} {
		if _, err := NormalizeParams("building", nil, patch); err == nil {
			t.Fatalf("%s accepted: %#v", name, patch)
		}
	}
	if _, err := NormalizeParams("tree_pine", nil, map[string]any{"height": float64(3)}); err == nil {
		t.Fatal("non-parameterized prop accepted params")
	}
	if params, err := NormalizeParams("tree_pine", nil, nil); err != nil || params != nil {
		t.Fatalf("non-parameterized default: %#v %v", params, err)
	}
}

func TestParamsGuideListsDependencies(t *testing.T) {
	guide := ParamsGuide()
	if !strings.Contains(guide["building"], "floors(1-80)") || !strings.Contains(guide["building"], "style(modern/glass") {
		t.Fatalf("unexpected guide: %q", guide["building"])
	}
	if _, ok := guide["tree_pine"]; ok {
		t.Fatal("guide contains a non-parameterized prop")
	}
}
