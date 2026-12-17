package drama

import (
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestOperationForJobReferences(t *testing.T) {
	ref := func(kind, role string) api.ReferenceBinding {
		return api.ReferenceBinding{Kind: kind, Role: role, ResourceID: "res-" + kind}
	}
	cases := []struct {
		kind string
		refs []api.ReferenceBinding
		want string
	}{
		{api.JobText, nil, "text"},
		{api.JobImage, nil, "text_to_image"},
		{api.JobImage, []api.ReferenceBinding{ref("image", "hero")}, "image_to_image"},
		{api.JobImage, []api.ReferenceBinding{{Kind: "image", ResourceID: ""}}, "text_to_image"},
		{api.JobVideo, nil, "text_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("image", "hero")}, "reference_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("image", "first_frame")}, "image_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("image", "first-frame")}, "image_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("image", "last_frame")}, "image_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("audio", "bgm")}, "audio_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("video", "source")}, "reference_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("image", "first_frame"), ref("image", "hero")}, "reference_to_video"},
		{api.JobVideo, []api.ReferenceBinding{ref("audio", "bgm"), ref("image", "first_frame")}, "image_to_video"},
		{api.JobRender, nil, ""},
		{"unknown", nil, ""},
	}
	for _, tc := range cases {
		if got := operationFor(tc.kind, tc.refs); got != tc.want {
			t.Fatalf("operationFor(%s, %+v) = %q, want %q", tc.kind, tc.refs, got, tc.want)
		}
	}
}
