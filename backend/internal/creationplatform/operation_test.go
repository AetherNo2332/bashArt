package creationplatform

import "testing"

func TestTaskTypeAndReferenceGroupKey(t *testing.T) {
	for capability, want := range map[Capability]string{
		CapabilityText:  "canvas_text",
		CapabilityImage: "canvas_image",
		CapabilityVideo: "canvas_video",
		CapabilityAudio: "canvas_audio",
		"previs":        "",
	} {
		if got := TaskType(capability); got != want {
			t.Fatalf("TaskType(%q) = %q, want %q", capability, got, want)
		}
	}
	for kind, want := range map[string]string{
		"image": "referenceImages",
		"video": "referenceVideos",
		"audio": "referenceAudios",
		"other": "",
	} {
		if got := ReferenceGroupKey(kind); got != want {
			t.Fatalf("ReferenceGroupKey(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestDeriveOperationRules(t *testing.T) {
	if got := DeriveOperation(CapabilityVideo, "extend", nil); got != "extend" {
		t.Fatalf("explicit operation = %q, want extend", got)
	}
	if got := DeriveOperation(CapabilityText, "", nil); got != "text" {
		t.Fatalf("text operation = %q, want text", got)
	}
	if got := DeriveOperation(CapabilityAudio, "", nil); got != "text_to_audio" {
		t.Fatalf("audio operation = %q, want text_to_audio", got)
	}
	if got := DeriveOperation(CapabilityImage, "", nil); got != "text_to_image" {
		t.Fatalf("image without refs = %q, want text_to_image", got)
	}
	if got := DeriveOperation(CapabilityImage, "", []ReferenceResource{{ResourceID: "img-1", Kind: "image"}}); got != "image_to_image" {
		t.Fatalf("image with ref = %q, want image_to_image", got)
	}

	videoCases := []struct {
		name string
		refs []ReferenceResource
		want string
	}{
		{name: "no refs", want: "text_to_video"},
		{name: "first frame", refs: []ReferenceResource{{ResourceID: "1", Kind: "image", Role: "first_frame"}}, want: "image_to_video"},
		{name: "last frame", refs: []ReferenceResource{{ResourceID: "1", Kind: "image", Role: "last_frame"}}, want: "image_to_video"},
		{name: "reference image", refs: []ReferenceResource{{ResourceID: "1", Kind: "image", Role: "reference"}}, want: "reference_to_video"},
		{name: "unlabelled image", refs: []ReferenceResource{{ResourceID: "1", Kind: "image"}}, want: "reference_to_video"},
		{name: "frame plus reference", refs: []ReferenceResource{{ResourceID: "1", Kind: "image", Role: "first_frame"}, {ResourceID: "2", Kind: "image", Role: "reference"}}, want: "reference_to_video"},
		{name: "video ref", refs: []ReferenceResource{{ResourceID: "1", Kind: "video"}}, want: "reference_to_video"},
		{name: "audio ref", refs: []ReferenceResource{{ResourceID: "1", Kind: "audio"}}, want: "audio_to_video"},
		{name: "frame with audio", refs: []ReferenceResource{{ResourceID: "1", Kind: "image", Role: "first_frame"}, {ResourceID: "2", Kind: "audio"}}, want: "image_to_video"},
	}
	for _, tc := range videoCases {
		if got := DeriveVideoOperation(tc.refs); got != tc.want {
			t.Fatalf("%s: DeriveVideoOperation = %q, want %q", tc.name, got, tc.want)
		}
	}
}
