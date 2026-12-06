package task

import (
	"testing"

	"yingce/backend/internal/platform"
)

type admissionStubHost struct {
	features []string
}

func (h *admissionStubHost) RequireFeature(name string) error {
	h.features = append(h.features, name)
	return nil
}

func TestRequireGenerationFeaturesSelectsWorkbenchGate(t *testing.T) {
	host := &admissionStubHost{}
	err := RequireGenerationFeatures(host, "canvas_image", "", false, map[string]any{
		"mode": "image", "metadata": map[string]any{"source": "workbench", "workbenchKind": "image"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(host.features) != 1 || host.features[0] != platform.FeatureImageWorkbench {
		t.Fatalf("image gate = %v", host.features)
	}
	video := &admissionStubHost{}
	err = RequireGenerationFeatures(video, "video_t2v", "video", false, map[string]any{"mode": "video"})
	if err != nil {
		t.Fatal(err)
	}
	if len(video.features) != 1 || video.features[0] != platform.FeatureVideoWorkbench {
		t.Fatalf("video gate = %v", video.features)
	}
}

func TestRequireGenerationFeaturesGatesOwnedEcommerceVideo(t *testing.T) {
	host := &admissionStubHost{}
	err := RequireGenerationFeatures(host, "canvas_video", "", true, map[string]any{"mode": "video"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{platform.FeatureVideoWorkbench}
	if len(host.features) != len(want) {
		t.Fatalf("owned video gates = %v", host.features)
	}
	for index := range want {
		if host.features[index] != want[index] {
			t.Fatalf("owned video gates = %v", host.features)
		}
	}
}

func TestRequireGenerationFeaturesIgnoresEcommerceMetadata(t *testing.T) {
	host := &admissionStubHost{}
	err := RequireGenerationFeatures(host, "canvas_text", "", false, map[string]any{
		"metadata": map[string]any{"source": "ecommerce-agent", "ecommerceProjectId": "project-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(host.features) != 0 {
		t.Fatalf("task core must not gate ecommerce from metadata: %v", host.features)
	}
}
