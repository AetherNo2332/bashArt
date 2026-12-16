package http_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/modules/drama/api"
)

func TestModule_RestartEpisodeRewindsAndRefusesInFlight(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w := env.createDraft(t, api.ModeAuto)
	ep := env.episode(t, w.ID)
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: ep.ID,
		Shots: []api.StoryboardShotInput{{Index: 1, DurationSeconds: 5, Action: "a"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: w.ID, EpisodeID: ep.ID, Content: "剧本"}); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{api.StagePrompt, api.StageConfirm, api.StageVideo} {
		if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: to}); err != nil {
			t.Fatalf("advance %s: %v", to, err)
		}
	}
	ec, err := env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	shot := ec.Shots[0].ID
	if _, err := env.m.RecordCut(ctx, owner, api.RecordCutRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shot, Kind: api.CutClip,
		AssetID: "a-clip", AssetVersion: 1, ResourceID: "res-clip", DurationMillis: 5000}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.RecordCut(ctx, owner, api.RecordCutRequest{WorkID: w.ID, EpisodeID: ep.ID, Kind: api.CutFinal,
		AssetID: "a-final", AssetVersion: 1, ResourceID: "res-final", DurationMillis: 5000}); err != nil {
		t.Fatal(err)
	}
	// Restarting a done episode rewinds it to script while old cuts stay stale.
	restarted, err := env.m.RestartEpisode(ctx, owner, w.ID, ep.ID)
	if err != nil || restarted.Stage != api.StageScript || restarted.Status != api.EpisodeInProgress {
		t.Fatalf("restart must rewind a done episode to script: %+v %v", restarted, err)
	}
	afterRestart, err := env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	current := 0
	for _, c := range afterRestart.Cuts {
		if c.State == api.CutCurrent {
			current++
		}
	}
	if current != 0 {
		t.Fatalf("restart must mark all previous cuts stale, %d still current", current)
	}
	// An in-flight job of the episode blocks a restart.
	job, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shot, Kind: api.JobVideo, InputHash: "restart-h"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := env.store.ClaimJob(ctx, job.ID, time.Now()); err != nil || !ok {
		t.Fatalf("claim job: %v %v", ok, err)
	}
	if _, err := env.m.RestartEpisode(ctx, owner, w.ID, ep.ID); !errors.Is(err, api.ErrShotInFlight) {
		t.Fatalf("in-flight episode restart must be refused, got %v", err)
	}
}
