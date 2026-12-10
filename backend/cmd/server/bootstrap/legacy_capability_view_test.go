package bootstrap

import (
	"yingce/backend/internal/generation"

	"testing"

	"yingce/backend/internal/model"
)

func TestCapabilityViewProjectsPresetsRatioSizeAndDefaults(t *testing.T) {

	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "gpt-image-2")

	profile.Image.Parameters = nil

	profile.Image.Size = generation.ImageSizeConfig{

		Parameter: "aspect_ratio",

		Values: []string{"1:1", "16:9", "9:16"},

		Default: "1:1",

		Presets: []ImageSizePreset{

			{Tier: "1k", Ratio: "16:9", Size: "1344x768", Width: 1344, Height: 768},

			{Tier: "2k", Ratio: "16:9", Size: "2688x1536", Width: 2688, Height: 1536},

			{Tier: "1k", Ratio: "1:1", Size: "1024x1024", Width: 1024, Height: 1024},
		},
	}

	profile.Image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}

	view, err := CapabilityViewFromModelConfig(profile, "image", string(model.ChannelInterfaceOpenAIImage))

	if err != nil {

		t.Fatal(err)

	}

	defaults := view.DefaultOptions()

	if defaults["size"] != "1:1" || defaults["imageResolution"] != "1k" {

		t.Fatalf("unexpected defaults: %+v", defaults)

	}

	if !view.Accepts("size", "16:9") || !view.Accepts("size", "1344x768") || view.Accepts("size", "2688x1536") || view.Accepts("size", "333x333") {

		t.Fatalf("unexpected Accepts behavior for size: 16:9=%v 1344x768=%v 2688x1536=%v 333x333=%v", view.Accepts("size", "16:9"), view.Accepts("size", "1344x768"), view.Accepts("size", "2688x1536"), view.Accepts("size", "333x333"))

	}

	if !view.AcceptsWithOptions("size", "2688x1536", map[string]any{"imageResolution": "2k"}) {

		t.Fatalf("AcceptsWithOptions should accept 2k preset pixel size")

	}

	if !view.Accepts("imageResolution", "2k") || view.Accepts("imageResolution", "8k") {

		t.Fatalf("unexpected Accepts behavior for imageResolution")

	}

	if got := len(view.Presets("1k")); got != 2 {

		t.Fatalf("Presets(1k) len = %d, want 2", got)

	}

	if got := view.RatioOf("2688x1536", "2k"); got != "16:9" {

		t.Fatalf("RatioOf(2688x1536, 2k) = %q, want 16:9", got)

	}

	if got := view.RatioOf("999x999", "2k"); got != "" {

		t.Fatalf("RatioOf(unknown) = %q, want empty", got)

	}

	if got := view.SizeOf("16:9", "2k"); got != "2688x1536" {

		t.Fatalf("SizeOf(16:9, 2k, openai-image) = %q, want 2688x1536", got)

	}

	if got := view.SizeOf("16:9", "2k", false); got != "16:9" {

		t.Fatalf("SizeOf(16:9, 2k, ratio) = %q, want 16:9", got)

	}

	if !view.SupportsInput("image", 0) {

		t.Fatalf("SupportsInput(image, 0) should be true")

	}

	if !view.SupportsOperation("text_to_image") {

		t.Fatalf("SupportsOperation should allow unrestricted operation")

	}

}
