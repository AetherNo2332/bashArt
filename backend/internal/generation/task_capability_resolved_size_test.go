package generation

import (
	"strings"
	"testing"
)

func TestImageQualityDoesNotSelectResolutionPresets(t *testing.T) {

	profile := DefaultImageCapabilityConfig("openai-image", "test")

	profile.Size = ImageSizeConfig{Parameter: "aspect_ratio", Values: []string{"1:1"}, Default: "1:1", Presets: []ImageSizePreset{

		{Tier: "1k", Ratio: "1:1", Size: "1024x1024", Width: 1024, Height: 1024},
	}}

	profile.Resolution = ImageResolutionConfig{Supported: false, Default: "auto"}

	profile.Quality = ImageQualityConfig{Supported: true, Values: []string{"medium", "high", "max"}, Default: "medium"}

	if err := ValidateImageCapabilityWithPresets(profile); err != nil {

		t.Fatalf("quality-only capability rejected: %v", err)

	}

	for _, quality := range profile.Quality.Values {

		input := Input{Mode: "image", Prompt: "local test", Config: Config{InterfaceType: "openai-image", Model: "test", Size: "1:1", Quality: quality, Count: "1"}}

		raw := map[string]any{"config": map[string]any{"size": "1:1", "quality": quality}}

		if err := validateImageTaskWithResolvedSize(raw, &input, profile); err != nil {

			t.Fatalf("quality %q rejected: %v", quality, err)

		}

		if input.Config.Size != "1024x1024" || input.Config.Quality != quality {

			t.Fatalf("quality changed preset or value: %+v", input.Config)

		}

	}

	profile.Resolution.Supported = true

	if err := ValidateImagePresetSelection(profile, "2k", "1:1"); err == nil {

		t.Fatal("independent resolution must still reject an undeclared combination")

	}

}

func TestValidateImageTaskAcceptsResolvedPresetPixelSize(t *testing.T) {

	profile := DefaultImageCapabilityConfig("openai-image", "gpt-image-2.5")

	profile.Size = ImageSizeConfig{

		Parameter: "aspect_ratio",

		Values: []string{"1:1", "4:3"},

		Default: "1:1",

		Presets: []ImageSizePreset{

			{Tier: "1k", Ratio: "1:1", Size: "1024x1024", Width: 1024, Height: 1024},

			{Tier: "1k", Ratio: "4:3", Size: "1360x1024", Width: 1360, Height: 1024},

			{Tier: "2k", Ratio: "4:3", Size: "2304x1728", Width: 2304, Height: 1728},
		},
	}

	profile.Quality = ImageQualityConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}

	raw := map[string]any{"config": map[string]any{"size": "4:3", "quality": "1k"}}

	taskInput := Input{Mode: "image", Prompt: "a simple circle", Config: Config{InterfaceType: "openai-image", Model: "gpt-image-2.5", Size: "4:3", Quality: "1k", Count: "1"}}

	if err := validateImageTaskWithResolvedSize(raw, &taskInput, profile); err != nil {

		t.Fatalf("resolve step error = %v", err)

	}

	if taskInput.Config.Size != "1360x1024" {

		t.Fatalf("resolved size = %q; want 1360x1024", taskInput.Config.Size)

	}

	if got := raw["config"].(map[string]any)["size"]; got != "1360x1024" {

		t.Fatalf("persisted config.size = %v; want 1360x1024", got)

	}

	// 执行前预检用同一份画像再校验已换算的像素值，必须通过。

	if err := ValidateImageTask(profile, taskInput); err != nil {

		t.Fatalf("provider preflight rejected the resolved pixel size: %v", err)

	}

	// 未声明的像素值仍然拒绝。

	undeclared := taskInput

	undeclared.Config.Size = "2000x2000"

	if err := ValidateImageTask(profile, undeclared); err == nil || !strings.Contains(err.Error(), "图片尺寸") {

		t.Fatalf("undeclared pixel size should stay rejected, got %v", err)

	}

	// 其他档位的 preset 像素值不能借低档质量通过。

	wrongTier := taskInput

	wrongTier.Config.Size = "2304x1728"

	if err := ValidateImageTask(profile, wrongTier); err == nil || !strings.Contains(err.Error(), "图片尺寸") {

		t.Fatalf("other-tier pixel size should stay rejected, got %v", err)

	}

}
