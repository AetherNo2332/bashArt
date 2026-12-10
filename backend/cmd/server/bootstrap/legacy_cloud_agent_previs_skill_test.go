package bootstrap

import (
	"testing"

	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
)

func TestDirectorDoesNotExposeManualBypass(t *testing.T) {
	properties := cloudAgentDirectorToolSchema(false)
	if _, ok := properties["manual"]; ok {
		t.Fatal("director schema still exposes manual")
	}
	catalog := previsagent.CatalogGuide()
	for _, key := range []string{"manual", "rules", "cameraMoves"} {
		if _, ok := catalog[key]; ok {
			t.Fatalf("scene catalog still exposes manual bypass key %q", key)
		}
	}
	for _, key := range []string{"props", "layouts", "params", "cameraRecipes"} {
		if _, ok := catalog[key]; !ok {
			t.Fatalf("scene catalog is missing directory key %q", key)
		}
	}
	if len(catalog) != 4 {
		t.Fatalf("scene catalog must contain only directory facts, got %#v", catalog)
	}
}
