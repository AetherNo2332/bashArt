package polling

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/generation/api"
)

func TestStart_DefaultsAndResumeRule(t *testing.T) {
	g, _ := New(Deps{})
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	video := g.Start("video", true, "", now)
	if video.Interval != 30*time.Second || video.Timeout != time.Hour || video.MaxNotFoundMisses != 3 ||
		video.MaxMalformedResponses != 3 || video.MaxDownloadTries != 3 || !g.ShouldCreate(video) {
		t.Fatalf("video defaults = %+v", video)
	}
	nonVideo := g.Start("image", true, "", now)
	if nonVideo.Interval != 2500*time.Millisecond || nonVideo.MaxNotFoundMisses != 1 {
		t.Fatalf("declarative non-video defaults = %+v", nonVideo)
	}
	nonDeclarative := g.Start("image", false, "", now)
	if nonDeclarative.Interval != 30*time.Second || nonDeclarative.MaxNotFoundMisses != 3 {
		t.Fatalf("non-declarative non-video defaults = %+v", nonDeclarative)
	}
	resumed := g.Start("video", true, "provider-123", now)
	if g.ShouldCreate(resumed) || resumed.ProviderRequestID != "provider-123" {
		t.Fatalf("resume state must skip create: %+v", resumed)
	}
}

func TestObserve_TracksMissLimitsAndResetsOnSuccess(t *testing.T) {
	g, _ := New(Deps{})
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	state := g.Start("video", true, "p1", now)
	var err error
	state, err = g.Observe(state, api.PollObservation{NotFound: true}, now.Add(time.Second))
	if err != nil || state.NotFoundMisses != 1 {
		t.Fatalf("first miss = %+v err=%v", state, err)
	}
	state, err = g.Observe(state, api.PollObservation{Malformed: true}, now.Add(2*time.Second))
	if err != nil || state.NotFoundMisses != 0 || state.MalformedResponses != 1 {
		t.Fatalf("malformed switch = %+v err=%v", state, err)
	}
	state, err = g.Observe(state, api.PollObservation{}, now.Add(3*time.Second))
	if err != nil || state.NotFoundMisses != 0 || state.MalformedResponses != 0 || state.NextPollAt != now.Add(3*time.Second+state.Interval) {
		t.Fatalf("success reset = %+v err=%v", state, err)
	}
	state, err = g.Observe(state, api.PollObservation{NotFound: true}, now.Add(4*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	state, err = g.Observe(state, api.PollObservation{NotFound: true}, now.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Observe(state, api.PollObservation{NotFound: true}, now.Add(7*time.Second)); !errors.Is(err, api.ErrPollNotFound) {
		t.Fatalf("third not-found miss = %v", err)
	}
	// Non-video declarative exhausts after one miss.
	image := g.Start("image", true, "", now)
	if _, err := g.Observe(image, api.PollObservation{NotFound: true}, now.Add(time.Second)); !errors.Is(err, api.ErrPollNotFound) {
		t.Fatalf("non-video first miss = %v", err)
	}
}

func TestObserve_MalformedLimitTimeoutAndDone(t *testing.T) {
	g, _ := New(Deps{})
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	state := g.Start("video", true, "p1", now)
	var err error
	for i := 0; i < 2; i++ {
		state, err = g.Observe(state, api.PollObservation{Malformed: true}, now.Add(time.Duration(i+1)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.Observe(state, api.PollObservation{Malformed: true}, now.Add(4*time.Second)); !errors.Is(err, api.ErrPollMalformed) {
		t.Fatalf("third malformed = %v", err)
	}
	if _, err := g.Observe(g.Start("video", true, "p1", now), api.PollObservation{}, now.Add(time.Hour+time.Second)); !errors.Is(err, api.ErrPollTimeout) {
		t.Fatalf("timeout = %v", err)
	}
	done, err := g.Observe(g.Start("video", true, "p1", now), api.PollObservation{Done: true, Status: "succeeded"}, now.Add(time.Second))
	if err != nil || !done.Done || done.Status != "succeeded" || !done.NextPollAt.IsZero() {
		t.Fatalf("done state = %+v err=%v", done, err)
	}
}
