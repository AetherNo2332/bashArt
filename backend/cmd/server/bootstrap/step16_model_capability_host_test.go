package bootstrap

import (
	"reflect"
	"testing"
	"yingce/backend/internal/generation"
)

func TestStep16GenerationAutoDLUsesPackagedScreenSpec(t *testing.T) {
	_, svc, _ := newStep16SupportTestService(t)
	runtime := &step16GenerationRuntime{svc: svc}
	profile := generation.DefaultModelCapabilityConfigForModel("autodl-comfyui", "minimax_h3_zm_u24")
	profile.Video.Resolutions = []string{"480p横", "768p(1:1)"}
	profile.Video.DefaultResolution = "768p(1:1)"
	profile.Video.FixedScreenSpec = &generation.VideoScreenSpecConfig{Resolutions: []string{"forged"}, DefaultResolution: "forged"}
	actual, err := runtime.normalizeCapability("video", "autodl-comfyui", "minimax_h3_zm_u24", profile)
	if err != nil {
		t.Fatal(err)
	}
	if actual.Video.FixedScreenSpec == nil || len(actual.Video.FixedScreenSpec.Resolutions) != 6 {
		t.Fatalf("package screen spec was not loaded: %#v", actual.Video)
	}
	if !reflect.DeepEqual(actual.Video.Resolutions, profile.Video.Resolutions) || actual.Video.DefaultResolution != profile.Video.DefaultResolution {
		t.Fatalf("selected resolutions changed: %#v", actual.Video)
	}
	if profile.Video.FixedScreenSpec.DefaultResolution != "forged" {
		t.Fatal("normalization mutated caller input")
	}
	if _, err := runtime.normalizeCapability("video", "autodl-comfyui", " ", profile); err == nil {
		t.Fatal("host accepted an empty workflow ID")
	}
}
