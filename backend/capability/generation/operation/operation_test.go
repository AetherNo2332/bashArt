package operation

import (
	"errors"
	"testing"

	"bashart/backend/capability/generation/api"
)

func TestDeriveVideoOperation_RoleAwareTable(t *testing.T) {
	g, _ := New(Deps{})
	allowed := []string{"text_to_video", "image_to_video", "reference_to_video", "audio_to_video"}
	cases := []struct {
		name string
		refs []api.ReferenceInput
		want string
	}{
		{"no refs", nil, "text_to_video"},
		{"first frame only", []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}}, "image_to_video"},
		{"last frame only", []api.ReferenceInput{{Kind: "image", Role: "last-frame", ID: "1"}}, "image_to_video"},
		{"first and last", []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}, {Kind: "image", Role: "last_frame", ID: "2"}}, "image_to_video"},
		{"reference image", []api.ReferenceInput{{Kind: "image", Role: "reference", ID: "1"}}, "reference_to_video"},
		{"unlabelled image", []api.ReferenceInput{{Kind: "image", ID: "1"}}, "reference_to_video"},
		{"frame plus reference", []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}, {Kind: "image", Role: "reference", ID: "2"}}, "reference_to_video"},
		{"video reference", []api.ReferenceInput{{Kind: "video", ID: "1"}}, "reference_to_video"},
		{"audio only", []api.ReferenceInput{{Kind: "audio", ID: "1"}}, "audio_to_video"},
		{"frame plus audio", []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}, {Kind: "audio", ID: "2"}}, "image_to_video"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := g.DeriveVideoOperation(tc.refs, allowed)
			if err != nil || got != tc.want {
				t.Fatalf("got %q err=%v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestDeriveVideoOperation_DisallowedAndEmptyProfileFailClosed(t *testing.T) {
	g, _ := New(Deps{})
	frame := []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}}
	if _, err := g.DeriveVideoOperation(frame, []string{"reference_to_video"}); !errors.Is(err, api.ErrOperationUnsupported) {
		t.Fatalf("first frame against reference-only profile = %v", err)
	}
	if _, err := g.DeriveVideoOperation(frame, []string{}); !errors.Is(err, api.ErrOperationUnsupported) {
		t.Fatalf("explicitly empty allowed list = %v", err)
	}
	if got, err := g.DeriveVideoOperation(frame, nil); err != nil || got != "image_to_video" {
		t.Fatalf("nil allowed list = %q err=%v", got, err)
	}
}
