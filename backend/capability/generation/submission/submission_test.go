package submission

import (
	"errors"
	"testing"

	"bashart/backend/capability/generation/api"
)

func spec() api.CapabilitySpec {
	step := 1.0
	max := 8.0
	return api.CapabilitySpec{
		Version: 3, Capability: "video",
		Operations: []string{"text_to_video", "image_to_video", "reference_to_video"},
		Inputs:     map[string]api.InputConstraint{"image": {Min: 0, Max: 3}},
		Options: map[string]api.OptionConstraint{
			"videoSeconds": {Min: floatPtr(1), Max: &max, Step: &step},
			"mode":         {Values: []any{"fast", "quality"}},
		},
		Resolutions: []api.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}, {Name: "720p", Width: 1280, Height: 720}},
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestFreeze_ResolvesResolutionWithinToleranceAndCopies(t *testing.T) {
	g, _ := New(Deps{})
	p := spec()
	req := api.SubmissionRequest{Capability: "video", Model: "m1", Resolution: "1080P", Width: 1921, Height: 1081,
		References: []api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "r1"}},
		Options:    map[string]any{"videoSeconds": 5, "mode": "fast"}}
	frozen, err := g.Freeze(&p, req, 3)
	if err != nil {
		t.Fatal(err)
	}
	if frozen.Operation != "image_to_video" || frozen.Resolution != "1080p" || frozen.Width != 1921 ||
		frozen.Height != 1081 || frozen.PixelCount != 1921*1081 || frozen.CapabilityVersion != 3 || frozen.Fingerprint == "" {
		t.Fatalf("frozen = %+v", frozen)
	}
	// Mutating the caller's profile or request must not alter the frozen copy.
	p.Operations[0] = "mutated"
	req.References[0].ID = "changed"
	req.Options["mode"] = "changed"
	if frozen.Spec.Operations[0] != "text_to_video" || frozen.References[0].ID != "r1" || frozen.Options["mode"] != "fast" {
		t.Fatalf("frozen snapshot aliases caller state: %+v", frozen)
	}
}

func TestFreeze_ResolutionDriftOverTwoPointFivePercentFailsClosed(t *testing.T) {
	g, _ := New(Deps{})
	p := spec()
	for _, dims := range [][2]int{{1920, 1080}, {1920, 1081}, {1900, 1070}, {1940, 1090}} {
		_, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "m1", Resolution: "1080p", Width: dims[0], Height: dims[1]}, 1)
		if err != nil {
			t.Fatalf("within tolerance %v rejected: %v", dims, err)
		}
	}
	for _, dims := range [][2]int{{1920, 1120}, {1280, 1080}, {1600, 900}, {2560, 1440}} {
		if _, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "m1", Width: dims[0], Height: dims[1]}, 1); !errors.Is(err, api.ErrResolutionMismatch) {
			t.Fatalf("drift %v = %v, want ErrResolutionMismatch", dims, err)
		}
	}
}

func TestFreeze_NeverFailsOpen(t *testing.T) {
	g, _ := New(Deps{})
	req := api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video"}
	if _, err := g.Freeze(nil, req, 1); !errors.Is(err, api.ErrCapabilityUnavailable) {
		t.Fatalf("nil profile = %v", err)
	}
	wrong := spec()
	wrong.Capability = "image"
	if _, err := g.Freeze(&wrong, req, 1); !errors.Is(err, api.ErrCapabilityUnsupported) {
		t.Fatalf("capability mismatch = %v", err)
	}
	empty := spec()
	empty.Operations = nil
	if _, err := g.Freeze(&empty, req, 1); !errors.Is(err, api.ErrCapabilityUnsupported) {
		t.Fatalf("missing operations profile = %v", err)
	}
	p := spec()
	if _, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "extend"}, 1); !errors.Is(err, api.ErrOperationUnsupported) {
		t.Fatalf("disallowed operation = %v", err)
	}
	if _, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video", Options: map[string]any{"unknown": 1}}, 1); !errors.Is(err, api.ErrCapabilityUnsupported) {
		t.Fatalf("unknown option = %v", err)
	}
	if _, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video",
		References: []api.ReferenceInput{{Kind: "video", ID: "v"}}}, 1); !errors.Is(err, api.ErrCapabilityUnsupported) {
		t.Fatalf("undeclared input kind = %v", err)
	}
}

func TestFreeze_OptionsAndReferenceBounds(t *testing.T) {
	g, _ := New(Deps{})
	p := spec()
	base := api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video"}
	badCases := []struct {
		name string
		req  api.SubmissionRequest
	}{
		{"seconds fractional step", api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video", Options: map[string]any{"videoSeconds": 2.5}}},
		{"seconds over max", api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video", Options: map[string]any{"videoSeconds": 9}}},
		{"mode not allowed", api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video", Options: map[string]any{"mode": "slow"}}},
		{"too many images", api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video",
			References: []api.ReferenceInput{{Kind: "image", Role: "reference", ID: "1"}, {Kind: "image", Role: "reference", ID: "2"}, {Kind: "image", Role: "reference", ID: "3"}, {Kind: "image", Role: "reference", ID: "4"}}}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := g.Freeze(&p, tc.req, 1); err == nil {
				t.Fatal("invalid request accepted")
			}
		})
	}
	if _, err := g.Freeze(&p, base, 1); err != nil {
		t.Fatalf("base request rejected: %v", err)
	}
	if _, err := g.Freeze(&p, api.SubmissionRequest{Capability: "video", Model: "", Operation: "text_to_video"}, 1); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing model = %v", err)
	}
}
