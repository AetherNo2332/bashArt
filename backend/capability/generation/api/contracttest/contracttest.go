// Package contracttest proves the generation engine contract through its api
// only. It exercises the fail-closed profile check and the polling transition.
package contracttest

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/generation/api"
)

// Run is generic so capability tests never need to spell api.Deps (G3).
func Run[T api.Engine](t *testing.T, newEngine func(api.Deps) (T, error)) {
	t.Helper()
	engine, err := newEngine(api.Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	t.Run("reference_roles_drive_video_operation", func(t *testing.T) {
		refs, err := engine.ParseReferences(json.RawMessage(`{"referenceImages":[{"resourceId":"first","role":"first-frame"},{"resourceId":"ref","role":"reference"}],"referenceVideos":[{"resourceId":"v"}]}`))
		if err != nil || len(refs) != 3 {
			t.Fatalf("parse = %+v err=%v", refs, err)
		}
		if refs[0].Role != "first_frame" || engine.NormalizeReferenceRole("last-frame") != "last_frame" {
			t.Fatalf("roles not normalized: %+v", refs)
		}
		got, err := engine.DeriveVideoOperation([]api.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "1"}, {Kind: "image", Role: "last_frame", ID: "2"}},
			[]string{"image_to_video", "reference_to_video"})
		if err != nil || got != "image_to_video" {
			t.Fatalf("frame derivation = %q err=%v", got, err)
		}
	})
	t.Run("capability_matching_is_fail_closed", func(t *testing.T) {
		request := api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video"}
		if _, err := engine.Freeze(nil, request, 1); !errors.Is(err, api.ErrCapabilityUnavailable) {
			t.Fatalf("nil profile = %v", err)
		}
		spec := &api.CapabilitySpec{Version: 2, Capability: "video", Operations: []string{"text_to_video"},
			Resolutions: []api.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}}}
		if _, err := engine.Freeze(spec, api.SubmissionRequest{Capability: "video", Model: "m1", Operation: "text_to_video", Resolution: "1080p", Width: 2200, Height: 1237}, 2); !errors.Is(err, api.ErrResolutionMismatch) {
			t.Fatalf("over-tolerance = %v", err)
		}
		frozen, err := engine.Freeze(spec, request, 2)
		if err != nil || frozen.Operation != "text_to_video" || frozen.Fingerprint == "" {
			t.Fatalf("freeze = %+v err=%v", frozen, err)
		}
	})
	t.Run("polling_resume_skips_create_and_success_stops", func(t *testing.T) {
		now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
		resumed := engine.StartPolling("video", true, "provider-1", now)
		if engine.ShouldCreate(resumed) {
			t.Fatal("resumed poll would create a duplicate provider task")
		}
		state, err := engine.ObservePolling(resumed, api.PollObservation{Done: true, Status: "succeeded"}, now.Add(time.Second))
		if err != nil || !state.Done || state.Status != "succeeded" {
			t.Fatalf("done state = %+v err=%v", state, err)
		}
		video := engine.StartPolling("video", true, "", now)
		if !engine.ShouldCreate(video) || video.Interval != 30*time.Second || video.MaxNotFoundMisses != 3 {
			t.Fatalf("video defaults = %+v", video)
		}
		image := engine.StartPolling("image", true, "", now)
		if image.Interval != 2500*time.Millisecond || image.MaxNotFoundMisses != 1 {
			t.Fatalf("non-video defaults = %+v", image)
		}
	})
}

// EmptyDeps returns the stateless engine dependency statement without making a
// capability test spell api.Deps (guard G3).
func EmptyDeps() api.Deps { return api.Deps{} }
