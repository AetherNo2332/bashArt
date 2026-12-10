package channeladmin

import (
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestVideoTestDefaultsFollowCapabilityProfile(t *testing.T) {
	tests := []struct {
		name           string
		profile        *VideoCapabilityConfig
		wantRatio      string
		wantResolution string
	}{
		{name: "nil profile falls back", profile: nil, wantRatio: "16:9", wantResolution: "720"},
		{name: "declared defaults win", profile: &VideoCapabilityConfig{Ratios: []string{"9:16", "16:9"}, DefaultRatio: "16:9", Resolutions: []string{"480p", "720p"}, DefaultResolution: "720p"}, wantRatio: "16:9", wantResolution: "720p"},
		{name: "first enum when no default", profile: &VideoCapabilityConfig{Ratios: []string{"1:1"}, Resolutions: []string{"768p横"}}, wantRatio: "1:1", wantResolution: "768p横"},
		{name: "empty profile falls back", profile: &VideoCapabilityConfig{}, wantRatio: "16:9", wantResolution: "720"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ratio, resolution := videoTestDefaults(tt.profile)
			if ratio != tt.wantRatio || resolution != tt.wantResolution {
				t.Fatalf("videoTestDefaults() = (%q, %q), want (%q, %q)", ratio, resolution, tt.wantRatio, tt.wantResolution)
			}
		})
	}
}

func TestVideoTestDefaultsResolveArkSeedanceEnum(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForModel("volcengine-ark-video", "doubao-seedance-2-0-mini-260615").Video
	_, resolution := videoTestDefaults(profile)
	if resolution == "" || resolution == "720" {
		t.Fatalf("Ark Seedance test resolution must come from the declared enum, got %q", resolution)
	}
	if got := generation.VideoResolutionNameRequest(profile, resolution); got != resolution {
		t.Fatalf("declared resolution %q must round-trip through the profile, got %q", resolution, got)
	}
}

func TestImageTestDefaultsUseModelCapability(t *testing.T) {

	tests := []struct {
		name string

		profile *ImageCapabilityConfig

		wantSize string

		wantQuality string
	}{

		{name: "legacy fallback", wantSize: "1024x1024", wantQuality: "auto"},

		{

			name: "fixed 2k model",

			profile: &ImageCapabilityConfig{

				Size: generation.ImageSizeConfig{Parameter: "size", Default: "2048x2048"},

				Quality: generation.ImageQualityConfig{Supported: false, Default: "auto"},
			},

			wantSize: "2048x2048",
		},

		{

			name: "provider selected size",

			profile: &ImageCapabilityConfig{

				Size: generation.ImageSizeConfig{Parameter: "none", Default: "auto"},

				Quality: generation.ImageQualityConfig{Supported: false},
			},
		},

		{

			name: "gpt image capability",

			profile: &ImageCapabilityConfig{

				Size: generation.ImageSizeConfig{Parameter: "size", Default: "1024x1536"},

				Quality: generation.ImageQualityConfig{Supported: true, Default: "high"},
			},

			wantSize: "1024x1536", wantQuality: "high",
		},
	}

	for _, test := range tests {

		t.Run(test.name, func(t *testing.T) {

			size, quality := imageTestDefaults(test.profile)

			if size != test.wantSize || quality != test.wantQuality {

				t.Fatalf("imageTestDefaults() = %q, %q; want %q, %q", size, quality, test.wantSize, test.wantQuality)

			}

		})

	}

}

func TestVideoTestSecondsFollowsDeclaredDefault(t *testing.T) {
	if got := videoTestSeconds(nil); got != 6 {
		t.Fatalf("videoTestSeconds(nil) = %d, want 6", got)
	}
	novita := generation.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceNovitaVideo), "").Video
	if got := videoTestSeconds(novita); got != 5 {
		t.Fatalf("enum 5/10 profile test seconds = %d, want 5", got)
	}
	veo := generation.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceGeminiVeo), "").Video
	if got := videoTestSeconds(veo); got != veo.Duration.Default {
		t.Fatalf("veo test seconds = %d, want declared default %d", got, veo.Duration.Default)
	}
}
