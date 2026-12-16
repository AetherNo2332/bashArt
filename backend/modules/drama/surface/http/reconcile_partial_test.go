package http_test

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestModule_ReconcileContinuesAfterOneJobError(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "并行对账", Mode: api.ModeAuto, Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Title: "一", Content: "正文"}}}); err != nil {
		t.Fatal(err)
	}
	eps, err := env.m.AutoSplitEpisodes(ctx, owner, api.AutoSplitRequest{WorkID: w.ID})
	if err != nil || len(eps) != 1 {
		t.Fatalf("auto split: %v %v", eps, err)
	}
	epID := eps[0].ID
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: epID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "a"}, {Index: 2, DurationSeconds: 5, Action: "b"},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{api.StagePrompt, api.StageConfirm, api.StageVideo} {
		if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: epID, ToStage: to}); err != nil {
			t.Fatalf("advance %s: %v", to, err)
		}
	}
	ec, err := env.m.EpisodeContext(ctx, owner, w.ID, epID)
	if err != nil || len(ec.Shots) != 2 {
		t.Fatalf("episode context: %v %v", ec, err)
	}
	if _, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: ec.Shots[0].ID, Kind: api.JobVideo, InputHash: "p-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: ec.Shots[1].ID, Kind: api.JobVideo, InputHash: "p-2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.StartWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	dispatched, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil || len(dispatched.Items) != 2 {
		t.Fatalf("dispatch: %+v %v", dispatched, err)
	}
	job1, err := env.store.Job(ctx, env.tasks.submits[0].JobID)
	if err != nil {
		t.Fatal(err)
	}
	job2, err := env.store.Job(ctx, env.tasks.submits[1].JobID)
	if err != nil {
		t.Fatal(err)
	}
	// The first job's task snapshot is temporarily unreadable; the second is
	// settled with a readable output. Reconciliation must still apply the
	// second before returning the first error for the outbox retry.
	originalView1 := env.tasks.views[job1.TaskID]
	delete(env.tasks.views, job1.TaskID)
	v := env.tasks.views[job2.TaskID]
	v.Status = "succeeded"
	v.Resources = []api.TaskResource{{ID: "res-2", Kind: "video", ResourceID: "res-2", AssetID: "asset-2", AssetVersion: 1}}
	env.tasks.views[job2.TaskID] = v
	env.billing.orders[v.OrderID] = api.BillingOrder{OrderID: v.OrderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
	outcomes, err := env.m.ReconcileWork(ctx, owner, w.ID)
	if err == nil || !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("the unreadable snapshot error must be returned, got %v", err)
	}
	if len(outcomes) != 1 || !outcomes[0].Applied || outcomes[0].Job.ID != job2.ID || len(outcomes[0].Cuts) != 1 {
		t.Fatalf("reconcile must keep going for the other running job: %+v", outcomes)
	}
	// After the first snapshot becomes readable again, a later pass finishes it.
	restored := originalView1
	restored.Status = "succeeded"
	restored.Resources = []api.TaskResource{{ID: "res-1", Kind: "video", ResourceID: "res-1", AssetID: "asset-1", AssetVersion: 1}}
	env.tasks.views[job1.TaskID] = restored
	env.billing.orders[restored.OrderID] = api.BillingOrder{OrderID: restored.OrderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
	second, err := env.m.ReconcileWork(ctx, owner, w.ID)
	if err != nil || len(second) != 1 || !second[0].Applied || second[0].Job.ID != job1.ID || len(second[0].Cuts) != 1 {
		t.Fatalf("later reconcile pass must finish the retried job: %+v %v", second, err)
	}
	epsAfter, err := env.m.ListEpisodes(ctx, owner, w.ID)
	if err != nil || epsAfter[0].Stage != api.StageRender {
		t.Fatalf("second current clip must advance the episode to render: %+v %v", epsAfter, err)
	}
}
