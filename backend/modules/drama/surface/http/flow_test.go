package http_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/modules/drama/api"
	dramahttp "bashart/backend/modules/drama/surface/http"
)

func doJSON(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeInto[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("unexpected status %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

// TestHandler_DramaProductionFlow drives one complete single-episode auto-mode
// production through the real HTTP routes, the real module and the SQLite
// store, with only the external capability ports faked.
func TestHandler_DramaProductionFlow(t *testing.T) {
	env := newTestEnv(t)
	h, err := dramahttp.New(dramahttp.Deps{
		Service: env.m,
		Principal: func(*http.Request) (api.Caller, error) {
			return owner, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	work := decodeInto[struct {
		ID string `json:"id"`
	}](t, doJSON(t, h, http.MethodPost, "/api/drama/works", `{"title":"HTTP短剧","mode":"auto","concurrency":2}`), http.StatusCreated)
	if work.ID == "" {
		t.Fatal("create work returned no id")
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/chapters/import",
		`{"revision":1,"chapters":[{"title":"一","content":"第一章正文"}]}`); rec.Code != http.StatusOK {
		t.Fatalf("import chapters = %d %s", rec.Code, rec.Body.String())
	}
	eps := decodeInto[[]api.Episode](t, doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/episodes/auto-split",
		`{"per_episode":1}`), http.StatusCreated)
	if len(eps) != 1 {
		t.Fatalf("expected one episode, got %d", len(eps))
	}
	epID := eps[0].ID
	base := "/api/drama/works/" + work.ID + "/episodes/" + epID
	if rec := doJSON(t, h, http.MethodPost, base+"/storyboard",
		`{"shots":[{"index":1,"duration_seconds":5,"action":"a"}]}`); rec.Code != http.StatusCreated {
		t.Fatalf("storyboard = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, base+"/script", `{"content":"剧本正文"}`); rec.Code != http.StatusCreated {
		t.Fatalf("script = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, base+"/advance", `{"to_stage":"prompt"}`); rec.Code != http.StatusOK {
		t.Fatalf("advance to prompt = %d %s", rec.Code, rec.Body.String())
	}
	ctxView := decodeInto[api.EpisodeContext](t, doJSON(t, h, http.MethodGet, base+"/context", ""), http.StatusOK)
	if len(ctxView.Shots) != 1 {
		t.Fatalf("expected one shot in context, got %d", len(ctxView.Shots))
	}
	shotID := ctxView.Shots[0].ID
	if rec := doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/shots/"+shotID+"/prompt",
		fmt.Sprintf(`{"prompt":%q}`, strings.Repeat("字", 300))); rec.Code != http.StatusCreated {
		t.Fatalf("prompt = %d %s", rec.Code, rec.Body.String())
	}
	for _, stage := range []string{"confirm", "video"} {
		if rec := doJSON(t, h, http.MethodPost, base+"/advance", fmt.Sprintf(`{"to_stage":%q}`, stage)); rec.Code != http.StatusOK {
			t.Fatalf("advance to %s = %d %s", stage, rec.Code, rec.Body.String())
		}
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/start", ""); rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	job := decodeInto[api.Job](t, doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/jobs",
		fmt.Sprintf(`{"episode_id":%q,"shot_id":%q,"kind":"video","input_hash":"http-flow-h"}`, epID, shotID)), http.StatusCreated)
	dispatch := decodeInto[api.DispatchResult](t, doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/dispatch", ""), http.StatusOK)
	if len(dispatch.Items) != 1 || dispatch.Items[0].TaskID == "" {
		t.Fatalf("expected one dispatched job, got %+v", dispatch)
	}
	taskID := dispatch.Items[0].TaskID
	if env.tasks.submits[0].Operation != "text_to_video" {
		t.Fatalf("a video job without references must request text_to_video, got %q", env.tasks.submits[0].Operation)
	}
	if env.tasks.submits[0].Resolution != "" {
		t.Fatalf("a job must not pass the display aspect ratio as a provider resolution preset: %q", env.tasks.submits[0].Resolution)
	}

	// The task snapshot now has a readable, asset-linked video output and the
	// billing order is settled: reconcile must materialize the clip.
	view := env.tasks.views[taskID]
	view.Status = "succeeded"
	view.Resources = []api.TaskResource{{
		ID: "res-" + shotID, Kind: "video", ResourceID: "res-" + shotID,
		AssetID: "asset-" + shotID, AssetVersion: 1,
	}}
	env.tasks.views[taskID] = view
	env.billing.orders[view.OrderID] = api.BillingOrder{OrderID: view.OrderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
	reconciled := decodeInto[[]api.JobResultOutcome](t, doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/reconcile", ""), http.StatusOK)
	if len(reconciled) != 1 || !reconciled[0].Applied || reconciled[0].Job.ID != job.ID || len(reconciled[0].Cuts) != 1 {
		t.Fatalf("reconcile must materialize one clip: %+v", reconciled)
	}
	ctxView = decodeInto[api.EpisodeContext](t, doJSON(t, h, http.MethodGet, base+"/context", ""), http.StatusOK)
	if ctxView.Episode.Stage != api.StageRender {
		t.Fatalf("all clips must move the episode to render, got %s", ctxView.Episode.Stage)
	}
	finalCut := decodeInto[api.Cut](t, doJSON(t, h, http.MethodPost, base+"/compose", ""), http.StatusCreated)
	if finalCut.Kind != api.CutFinal || finalCut.State != api.CutCurrent {
		t.Fatalf("compose must return the final cut: %+v", finalCut)
	}
	ctxView = decodeInto[api.EpisodeContext](t, doJSON(t, h, http.MethodGet, base+"/context", ""), http.StatusOK)
	if ctxView.Episode.Stage != api.StageDone || ctxView.Episode.Status != api.EpisodeDone {
		t.Fatalf("composed episode must be done: %+v", ctxView.Episode)
	}
	// Export records a package through the injected packager (the fake here);
	// the production executor is supplied by assembly and never fabricated here.
	rec := doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/exports", `{}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("export package record = %d %s", rec.Code, rec.Body.String())
	}
	// The work-level advance route is a quiet no-op once every episode is done.
	advance := decodeInto[api.WorkAdvance](t, doJSON(t, h, http.MethodPost, "/api/drama/works/"+work.ID+"/advance", ""), http.StatusOK)
	if len(advance.Outcomes) != 0 || len(advance.Dispatch.Items) != 0 {
		t.Fatalf("work-level advance after completion must be a quiet no-op: %+v", advance)
	}
	// Unknown route is a 404 and does not touch the store.
	before := len(env.tasks.submits)
	if rec := doJSON(t, h, http.MethodGet, "/api/drama/nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route = %d", rec.Code)
	}
	if len(env.tasks.submits) != before {
		t.Fatal("unknown route must not submit tasks")
	}
}
