package http_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	taskapi "bashart/backend/capability/task/api"
	fsubmission "bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
	canvashttp "bashart/backend/modules/canvas/surface/http"
)

type fakeSubmissionView struct {
	view api.SubmissionView
	err  error
}

func (f fakeSubmissionView) View(_ context.Context, _ api.Principal, _, _ string) (api.SubmissionView, error) {
	return f.view, f.err
}

// fakeTasks implements taskapi.ControlPlane; only SubmitForPrincipal is exercised.
type fakeTasks struct {
	last taskapi.Submission
	err  error
}

func (f *fakeTasks) SubmitForPrincipal(_ context.Context, _ taskapi.Principal, sub taskapi.Submission) (taskapi.Handle, error) {
	f.last = sub
	if f.err != nil {
		return taskapi.Handle{}, f.err
	}
	return taskapi.Handle{TaskID: "task-1", OrderID: "order-1", Status: "queued"}, nil
}
func (f *fakeTasks) SubmitControlLease(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
	return taskapi.Handle{}, errors.New("unused")
}
func (f *fakeTasks) QuoteTask(context.Context, taskapi.Principal, taskapi.Target, taskapi.Intent) (taskapi.TaskQuote, error) {
	return taskapi.TaskQuote{}, errors.New("unused")
}
func (f *fakeTasks) Snapshot(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
	return taskapi.TaskSnapshot{}, errors.New("unused")
}
func (f *fakeTasks) ListTasks(context.Context, taskapi.Principal, taskapi.TaskListQuery) (taskapi.TaskListPage, error) {
	return taskapi.TaskListPage{}, errors.New("unused")
}
func (f *fakeTasks) CancelTask(context.Context, taskapi.Principal, string, string) (taskapi.Handle, error) {
	return taskapi.Handle{}, errors.New("unused")
}
func (f *fakeTasks) RetryTask(context.Context, taskapi.Principal, string) (taskapi.RetryAuthorization, error) {
	return taskapi.RetryAuthorization{}, errors.New("unused")
}
func (f *fakeTasks) RescueMedia(context.Context, taskapi.Principal, string) (taskapi.TaskRescueResult, error) {
	return taskapi.TaskRescueResult{}, errors.New("unused")
}
func (f *fakeTasks) TypeForCapability(string) string { return "" }

func newSubmitHarness(t *testing.T, view api.SubmissionView, viewErr error, task *fakeTasks) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := canvashttp.NewSubmitHandler(canvashttp.SubmitDeps{
		Submission: fakeSubmissionView{view: view, err: viewErr},
		Tasks:      task,
		Principal: func(*http.Request) (api.Principal, error) {
			return api.Principal{UserID: "alice", OwnerKind: "user", Actor: "user"}, nil
		},
		TaskPrincipal: func(p api.Principal) taskapi.Principal {
			return taskapi.Principal{UserID: p.UserID, OwnerKind: p.OwnerKind, Actor: p.Actor}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /api/canvases/{id}/submissions", handler)
	req := httptest.NewRequest(http.MethodPost, "/api/canvases/canvas-1/submissions",
		strings.NewReader(`{"nodeId":"node-1","idempotencyKey":"idem-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestCanvasSubmitHandlerMapsViewToTaskSubmission(t *testing.T) {
	snapshot := fsubmission.Submission{
		Kind: "image.generate", OwnerScope: "alice",
		Content: fsubmission.Content{Text: "hello"},
		Refs: []fsubmission.Ref{
			{Index: 1, Kind: fsubmission.RefImage, Role: "style", Media: fsubmission.Media{AssetID: "asset-1", Version: 2}},
			{Index: 2, Kind: fsubmission.RefText, Media: fsubmission.Media{Text: "inline"}},
		},
	}
	frozen, err := fsubmission.Freeze(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	view := api.SubmissionView{
		CanvasID: "canvas-1", NodeID: "node-1", NodeType: "image", Capability: "image",
		Model: "model-x", Prompt: "hello", Options: map[string]any{"ratio": "1:1", "count": float64(1)},
		BusinessRef: "cvs1.canvas-1.node-1.0", Snapshot: frozen,
	}
	tasks := fakeTasks{}
	rec := newSubmitHarness(t, view, nil, &tasks)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := decodeMap(t, rec)
	if body["task_id"] != "task-1" || body["status"] != "queued" {
		t.Fatalf("handle body = %v", body)
	}
	got := tasks.last
	if got.Target.Kind != "canvas" || got.Target.ID != "canvas-1" || got.ConsumerKind != "canvas" ||
		got.BusinessRef != "cvs1.canvas-1.node-1.0" || got.IdempotencyKey != "idem-1" {
		t.Fatalf("task submission envelope = %+v", got)
	}
	if got.Intent.Capability != "image" || got.Intent.Model != "model-x" || got.Intent.Prompt != "hello" {
		t.Fatalf("task intent = %+v", got.Intent)
	}
	if len(got.Intent.References) != 1 || got.Intent.References[0].ResourceID != "asset-1" ||
		got.Intent.References[0].Kind != "image" || got.Intent.References[0].Role != "style" {
		t.Fatalf("task references = %+v (text refs must stay out of asset references)", got.Intent.References)
	}
	if got.Snapshot == nil || got.Snapshot.Fingerprint != frozen.Fingerprint {
		t.Fatalf("snapshot not forwarded verbatim: %+v", got.Snapshot)
	}
}

func TestCanvasSubmitHandlerErrorMapping(t *testing.T) {
	// Canvas classified error passes through before touching task.
	rec := newSubmitHarness(t, api.SubmissionView{},
		api.NewError(api.ReasonInvalidCommand, "no model").WithSubcode(api.SubcodeModelMissing), &fakeTasks{})
	if rec.Code != http.StatusBadRequest || decodeMap(t, rec)["subcode"] != "model_missing" {
		t.Fatalf("canvas error mapping = %d %s", rec.Code, rec.Body.String())
	}
	rec = newSubmitHarness(t, api.SubmissionView{}, api.ErrEntityDeleted, &fakeTasks{})
	if rec.Code != http.StatusNotFound || decodeMap(t, rec)["reason"] != "entity_deleted" {
		t.Fatalf("entity_deleted mapping = %d %s", rec.Code, rec.Body.String())
	}
	// Task classified errors are mapped without leaking task wire shapes.
	rec = newSubmitHarness(t, api.SubmissionView{}, nil, &fakeTasks{err: taskapi.ErrInvalid})
	if rec.Code != http.StatusBadRequest || decodeMap(t, rec)["reason"] != "invalid_command" {
		t.Fatalf("task invalid mapping = %d %s", rec.Code, rec.Body.String())
	}
	rec = newSubmitHarness(t, api.SubmissionView{}, nil, &fakeTasks{err: taskapi.ErrDenied})
	if rec.Code != http.StatusForbidden || decodeMap(t, rec)["reason"] != "unauthorized" {
		t.Fatalf("task denied mapping = %d %s", rec.Code, rec.Body.String())
	}
	rec = newSubmitHarness(t, api.SubmissionView{}, nil, &fakeTasks{err: taskapi.ErrBillingUnavailable})
	if rec.Code != http.StatusServiceUnavailable || decodeMap(t, rec)["code"] != "canvas.task_unavailable" {
		t.Fatalf("task unavailable mapping = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCanvasSubmitHandlerRejectsBadRequest(t *testing.T) {
	handler, err := canvashttp.NewSubmitHandler(canvashttp.SubmitDeps{
		Submission: fakeSubmissionView{}, Tasks: &fakeTasks{},
		Principal: func(*http.Request) (api.Principal, error) {
			return api.Principal{UserID: "alice"}, nil
		},
		TaskPrincipal: func(p api.Principal) taskapi.Principal { return taskapi.Principal{UserID: p.UserID} },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /api/canvases/{id}/submissions", handler)
	for _, body := range []string{`{"nodeId":"","idempotencyKey":"k"}`, `{"nodeId":"n","idempotencyKey":""}`, `{"nodeId":"n","idempotencyKey":"k","extra":1}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/canvases/c1/submissions", strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || decodeMap(t, rec)["reason"] != "invalid_command" {
			t.Fatalf("body %s → %d %s", body, rec.Code, rec.Body.String())
		}
	}
}
