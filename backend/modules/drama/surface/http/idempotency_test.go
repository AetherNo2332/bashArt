package http_test

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestModule_EnqueueJobIdempotencyKeyReplays(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w := env.createDraft(t, api.ModeAuto)
	ep := env.episode(t, w.ID)
	req := api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: ep.ID, Kind: api.JobText, InputHash: "h-idem", InputJSON: "prompt", IdempotencyKey: "shot-1-prompt-v1"}
	j1, err := env.m.EnqueueJob(ctx, owner, req)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := env.m.EnqueueJob(ctx, owner, req)
	if err != nil || replayed.ID != j1.ID || replayed.IdempotencyKey != j1.IdempotencyKey {
		t.Fatalf("idempotent replay must return the original job: %+v %+v %v", j1, replayed, err)
	}
	all, err := env.store.JobsByWork(ctx, w.ID)
	if err != nil || len(all) != 1 {
		t.Fatalf("replay must not create a second job: %d %v", len(all), err)
	}
	changedInput := req
	changedInput.InputHash = "h-other"
	if _, err := env.m.EnqueueJob(ctx, owner, changedInput); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("same key with a different input must conflict, got %v", err)
	}
	changedPriority := req
	changedPriority.Priority = 5
	if _, err := env.m.EnqueueJob(ctx, owner, changedPriority); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("same key with a different priority must conflict, got %v", err)
	}
	otherKey := req
	otherKey.IdempotencyKey = "shot-1-prompt-v2"
	otherKey.InputHash = "h-2"
	j3, err := env.m.EnqueueJob(ctx, owner, otherKey)
	if err != nil || j3.ID == j1.ID {
		t.Fatalf("a new key with a new input must create a new job: %+v %v", j3, err)
	}
	// Another caller cannot reuse the key to reach the owner's job.
	if _, err := env.m.EnqueueJob(ctx, api.Caller{UserID: "intruder"}, req); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("foreign caller must be denied before any key lookup, got %v", err)
	}
}
