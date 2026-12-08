package generation

import (
	"encoding/json"
	"testing"
)

func TestSelectVideoOperation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		operations       []string
		defaultOperation string
		images           int
		videos           int
		audios           int
		want             string
	}{
		{"unrestricted-default", nil, "", 0, 0, 0, "text_to_video"},
		{"unrestricted-video", nil, "", 0, 1, 0, "reference_to_video"},
		{"unrestricted-image", nil, "", 1, 0, 0, "reference_to_video"},
		{"unrestricted-audio", nil, "", 0, 0, 1, "audio_to_video"},
		{"image-prefers-reference", []string{"reference_to_video", "image_to_video"}, "", 1, 0, 0, "reference_to_video"},
		{"image-falls-back", []string{"image_to_video"}, "", 1, 0, 0, "image_to_video"},
		{"keeps-default-when-supported", []string{"reference_to_video", "image_to_video"}, "image_to_video", 1, 0, 0, "image_to_video"},
		{"video-operation", []string{"reference_to_video"}, "", 0, 1, 0, "reference_to_video"},
		{"audio-falls-back", []string{"reference_to_video"}, "", 0, 0, 1, "reference_to_video"},
		{"no-fit", []string{"text_to_video"}, "", 1, 0, 0, ""},
	} {
		got := SelectVideoOperation(tc.operations, tc.defaultOperation, tc.images, tc.videos, tc.audios)
		if got != tc.want {
			t.Errorf("%s: SelectVideoOperation = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestApplyMediaCatalogDefaults(t *testing.T) {
	current := MediaDefaults{Mode: "image"}
	filled, err := ApplyMediaCatalogDefaults(current, map[string]any{"size": "1024x1024", "quality": "high", "vquality": "720p"})
	if err != nil {
		t.Fatal(err)
	}
	if filled.Size != "1024x1024" || filled.Quality != "high" {
		t.Fatalf("image defaults = %+v", filled)
	}
	explicit := MediaDefaults{Mode: "image", Size: "512x512", Quality: "low"}
	kept, err := ApplyMediaCatalogDefaults(explicit, map[string]any{"size": "1024x1024", "quality": "high"})
	if err != nil || kept.Size != "512x512" || kept.Quality != "low" {
		t.Fatalf("explicit values overwritten: %+v %v", kept, err)
	}

	video, err := ApplyMediaCatalogDefaults(MediaDefaults{Mode: "video", VideoGenerateAudio: boolPtr(false)}, map[string]any{"vquality": "1080p", "videoSeconds": float64(8), "videoGenerateAudio": true})
	if err != nil {
		t.Fatal(err)
	}
	if video.Quality != "1080p" || video.DurationSeconds != 8 || video.VideoGenerateAudio == nil || *video.VideoGenerateAudio {
		t.Fatalf("video defaults = %+v", video)
	}
	for _, seconds := range []any{5, int32(6), int64(7), "9", float64(10)} {
		got, err := ApplyMediaCatalogDefaults(MediaDefaults{Mode: "video"}, map[string]any{"videoSeconds": seconds})
		if err != nil {
			t.Fatalf("seconds %v: %v", seconds, err)
		}
		if got.DurationSeconds == 0 {
			t.Fatalf("seconds %v not applied", seconds)
		}
	}
	for _, seconds := range []any{float64(7.5), "abc", json.Number("x")} {
		if _, err := ApplyMediaCatalogDefaults(MediaDefaults{Mode: "video"}, map[string]any{"videoSeconds": seconds}); err == nil {
			t.Fatalf("invalid duration %v accepted", seconds)
		}
	}
}

func TestApplyMediaCatalogDefaultsNil(t *testing.T) {
	current := MediaDefaults{Mode: "video", Size: "keep"}
	got, err := ApplyMediaCatalogDefaults(current, nil)
	if err != nil || got != current {
		t.Fatalf("nil defaults changed the request: %+v %v", got, err)
	}
}

func boolPtr(value bool) *bool { return &value }
