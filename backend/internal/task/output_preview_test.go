package task

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func TestSummaryRejectsNoncanonicalMediaReferences(t *testing.T) {
	for _, raw := range []string{
		`{"video":{"url":"https://cdn.example/video.mp4","posterUrl":"https://cdn.example/poster.jpg"}}`,
		`{"video":{"url":"https://cdn.example/api/resources/video-1/file"}}`,
		`{"video":{"url":"//cdn.example/api/resources/video-1/file"}}`,
		`{"video":{"url":"file:///tmp/output.mp4","posterUrl":"C:\\Temp\\poster.png"}}`,
		`{"images":[{"dataUrl":"data:image/png;base64,AAAA"}]}`,
		`{"url":"/api/resources/video-1/thumbnail","poster":"/api/resources/poster-1/file?token=abc"}`,
		`{"url":"/api/resources/%2E%2E/file","posterUrl":"/tmp/output.png"}`,
		`{"video":{"resourceId":"https://cdn.example/output.mp4"}}`,
		`{"video":{"storageKey":"resource:unrelated"},"references":[{"resourceId":"unrelated"}]}`,
		`{"metadata":{"mediaDescriptor":{"origin":"store","resourceId":"unrelated"}}}`,
	} {
		summary := SummaryOf(model.Task{Type: "canvas_video", ResultJSON: raw})
		if summary.PreviewMedia != nil || summary.PreviewPosterMedia != nil || summary.PreviewKind != "" {
			t.Errorf("unexpected preview for %s: %+v", raw, summary)
		}
	}
}

func TestSummaryAcceptsStoredPosterWithoutSafeVideo(t *testing.T) {
	summary := SummaryOf(model.Task{
		Type:       "canvas_video",
		ResultJSON: `{"video":{"url":"https://cdn.example/output.mp4","posterUrl":"/api/resources/poster-1/file"}}`,
	})
	if summary.PreviewMedia != nil || summary.PreviewKind != "" || summary.PreviewPosterMedia == nil ||
		summary.PreviewPosterMedia.Origin != assets.MediaOriginStore || summary.PreviewPosterMedia.ResourceID != "poster-1" {
		t.Fatalf("unexpected poster-only preview: %+v", summary)
	}
}

func TestSummarySelectsTypedDirectAndCleanedMedia(t *testing.T) {
	sealed, err := assets.SealMediaDelivery(make([]byte, 32), "https://cdn.example/result.mp4", time.Unix(2_000_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := json.Marshal(sealed)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"video":{"resourceId":"legacy-video","url":"https://cdn.example/stale.mp4",` +
		`"mediaDescriptor":{"origin":"direct","resourceId":"cache-id","mimeType":"video/mp4","sizeBytes":0,"sealed":` + string(delivery) +
		`},"poster":{"resourceId":"legacy-poster","mediaDescriptor":{"origin":"cleaned","mimeType":"image/png"}}}}`
	summary := SummaryOf(model.Task{Type: "canvas_video", ResultJSON: raw})
	preview := summary.PreviewMedia
	if preview == nil || preview.Origin != assets.MediaOriginDirect || preview.ResourceID != "cache-id" ||
		preview.Sealed == nil || *preview.Sealed != sealed || preview.SizeBytes == nil || *preview.SizeBytes != 0 || summary.PreviewKind != "video" {
		t.Fatalf("unexpected direct video: %+v (kind %q)", preview, summary.PreviewKind)
	}
	poster := summary.PreviewPosterMedia
	if poster == nil || poster.Origin != assets.MediaOriginCleaned || poster.ResourceID != "" || poster.Sealed != nil {
		t.Fatalf("unexpected cleaned poster: %+v", poster)
	}
	wire, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["previewMedia"] == nil || fields["previewPosterMedia"] == nil || fields["previewUrl"] != nil || fields["previewPosterUrl"] != nil ||
		strings.Contains(string(wire), "cdn.example") {
		t.Fatalf("unexpected summary wire fields: %s", wire)
	}
}

func TestSummaryKeepsCleanedImageAheadOfLegacyURL(t *testing.T) {
	summary := SummaryOf(model.Task{
		Type:       "canvas_image",
		ResultJSON: `{"images":[{"dataUrl":"/api/resources/old-image/file","mediaDescriptor":{"origin":"cleaned","mimeType":"image/png"}}]}`,
	})
	if summary.PreviewMedia == nil || summary.PreviewMedia.Origin != assets.MediaOriginCleaned ||
		summary.PreviewMedia.ResourceID != "" || summary.PreviewPosterMedia != summary.PreviewMedia || summary.PreviewKind != "image" {
		t.Fatalf("unexpected cleaned image or poster: %+v", summary)
	}
}

func TestSummaryDoesNotEchoPlaintextFromDescriptorFields(t *testing.T) {
	raw := `{"mediaDescriptor":{"origin":"direct","mimeType":"video/mp4; source=\"https://cdn.example/source\"",` +
		`"resourceId":"https://cdn.example/resource","sha256":"https://cdn.example/digest",` +
		`"sealed":{"iv":"data:image/png;base64,AAAA","ciphertext":"https://cdn.example/ciphertext"},` +
		`"url":"https://cdn.example/result"}}`
	summary := SummaryOf(model.Task{Type: "video", ResultJSON: raw})
	wire, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if summary.PreviewMedia == nil || summary.PreviewMedia.MimeType != "video/mp4" ||
		strings.Contains(string(wire), "cdn.example") || strings.Contains(string(wire), "data:") {
		t.Fatalf("unexpected summary wire fields: %s", wire)
	}
}
