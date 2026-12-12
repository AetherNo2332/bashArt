package provider

import (
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestMediaInputRulesFailClosed(t *testing.T) {
	if _, err := OpenAIImageInputURL(generation.Media{DataURL: "data:text/plain;base64,eA=="}); err == nil {
		t.Fatal("non-image data URL must be rejected")
	}
	if _, err := OpenAIImageInputURL(generation.Media{URL: "file:///tmp/a.png"}); err == nil {
		t.Fatal("local file URL must be rejected")
	}
	if got, err := OpenAIImageInputURL(generation.Media{DataURL: "data:image/png;base64,eA=="}); err != nil || got == "" {
		t.Fatalf("image data URL rejected: %q, %v", got, err)
	}
	if _, err := OpenAIVideoInputURL(generation.Media{DataURL: "data:image/png;base64,eA=="}); err == nil {
		t.Fatal("image data URL must not be accepted as video")
	}
	if got, err := OpenAIVideoInputURL(generation.Media{URL: "https://cdn.example.com/a.mp4"}); err != nil || got != "https://cdn.example.com/a.mp4" {
		t.Fatalf("public video URL rejected: %q, %v", got, err)
	}
	if IsPublicMediaURL("data:image/png;base64,eA==") || IsPublicMediaURL("javascript:alert(1)") {
		t.Fatal("non-http values must not be public media URLs")
	}
}

func TestMediaMimeDetectionAndStorageProvider(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if got := NormalizedMediaMimeType("application/octet-stream", png); got != "image/png" {
		t.Fatalf("detected mime = %q, want image/png", got)
	}
	if got := NormalizedMediaMimeType("image/webp; charset=binary", png); got != "image/webp" {
		t.Fatalf("declared mime = %q, want image/webp", got)
	}
	if ResourceUsesObjectStorage("local") || ResourceUsesObjectStorage("  ") {
		t.Fatal("local/empty provider must not count as object storage")
	}
	if !ResourceUsesObjectStorage("s3") {
		t.Fatal("s3 must count as object storage")
	}
}

func TestDecodeDataURLMediaRejectsNonDataURLAndBadBase64(t *testing.T) {
	if _, _, err := DecodeDataURLMedia("https://cdn.example.com/a.png", "image/png"); err == nil {
		t.Fatal("plain URL must be rejected by the queue decoder")
	}
	if _, _, err := DecodeDataURLMedia("data:image/png;base64,!!!", "image/png"); err == nil {
		t.Fatal("invalid base64 must be rejected")
	}
	raw, mimeType, err := DecodeDataURLMedia("data:image/png;base64,eA==", "")
	if err != nil || string(raw) != "x" || mimeType != "image/png" {
		t.Fatalf("decoded = (%q, %q, %v)", raw, mimeType, err)
	}
}

func TestVideoConfigPredicatesAreProtocolScoped(t *testing.T) {
	plan := generation.Config{BaseURL: "https://ark.example.com/api/plan/v3", Model: "seedance-1.0"}
	if !IsArkPlanVideoConfig(plan) || !IsSeedanceVideoConfig(plan) {
		t.Fatal("agent plan video should match")
	}
	image := generation.Config{BaseURL: "https://ark.example.com/api/plan/v3", Model: "seedream", InterfaceType: string(model.ChannelInterfaceVolcengineArkImage)}
	if IsArkPlanVideoConfig(image) || IsSeedanceVideoConfig(image) {
		t.Fatal("agent plan image must not match video predicates")
	}
	if NormalizeImageQuality("4K") != "high" || NormalizeImageQuality("odd") != "odd" {
		t.Fatal("image quality mapping changed")
	}
}
