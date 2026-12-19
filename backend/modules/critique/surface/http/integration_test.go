package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/review"
	"bashart/backend/modules/critique/rubric"
	"bashart/backend/modules/critique/store"

	_ "modernc.org/sqlite"
)

type httpSource struct {
	mu      sync.Mutex
	current string
	inputs  map[string][]api.ReviewInput
}

func (s *httpSource) ReviewSnapshot(ctx context.Context, caller api.Caller, source api.SourceRef) (api.ReviewSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if caller.UserID != "u1" || source.ObjectID != "asset-1" || source.Scope.ID != "asset-1" {
		return api.ReviewSnapshot{}, api.ErrNotFound
	}
	version := source.Version
	if version == "" {
		version = s.current
	}
	inputs, ok := s.inputs[version]
	if !ok {
		return api.ReviewSnapshot{}, api.ErrNotFound
	}
	return api.ReviewSnapshot{
		Source:           api.SourceRef{Scope: source.Scope, ObjectID: source.ObjectID, Version: version, Kind: source.Kind},
		Inputs:           append([]api.ReviewInput(nil), inputs...),
		InputFingerprint: api.FingerprintInputs(inputs),
	}, nil
}

type httpAuthorizer struct{ deny bool }

func (a *httpAuthorizer) Authorize(ctx context.Context, caller api.Caller, action string, target api.AuthTarget) error {
	if a.deny || caller.UserID != "u1" {
		return api.ErrDenied
	}
	return nil
}

type httpTask struct {
	id     string
	status string
	result []byte
}

type httpTasks struct {
	mu   sync.Mutex
	seq  int
	byID map[string]*httpTask
}

func (t *httpTasks) SubmitStep(ctx context.Context, caller api.Caller, sub api.StepSubmission) (api.StepHandle, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	id := fmt.Sprintf("http-task-%d", t.seq)
	t.byID[id] = &httpTask{id: id, status: api.TaskQueued}
	return api.StepHandle{TaskID: id, Status: api.TaskQueued}, nil
}

func (t *httpTasks) StepState(ctx context.Context, caller api.Caller, taskID string) (api.StepState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	task, ok := t.byID[taskID]
	if !ok {
		return api.StepState{}, fmt.Errorf("task %q not found", taskID)
	}
	return api.StepState{TaskID: task.id, Status: task.status, Result: append([]byte(nil), task.result...)}, nil
}

func (t *httpTasks) CancelStep(ctx context.Context, caller api.Caller, taskID string) (api.StepCancelResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	task, ok := t.byID[taskID]
	if !ok {
		return api.StepCancelResult{}, fmt.Errorf("task %q not found", taskID)
	}
	if task.status == api.TaskQueued || task.status == api.TaskRunning {
		task.status = api.TaskCanceled
		return api.StepCancelResult{Canceled: true, Status: api.TaskCanceled}, nil
	}
	return api.StepCancelResult{Canceled: false, Status: task.status}, nil
}

func (t *httpTasks) complete(taskID, raw string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	task := t.byID[taskID]
	task.status = api.TaskSucceeded
	task.result = []byte(raw)
}

const httpScene = `{"scene":"portrait","confidence":0.9,"reason":"人物主体清晰，姿态是画面核心"}`

func httpDimension(dimension string) string {
	switch dimension {
	case "composition":
		return `{"dimension":"composition","verdict":"concern","strengths":[{"dimension":"composition","title":"层次清楚","reason":"前景与背景层次可辨"}],"issues":[{"id":"comp-1","dimension":"composition","severity":"major","title":"主体偏左","reason":"主体贴近左边缘，右侧留白过大","evidence":"strong","location":{"scope":"box","box":{"x":0.05,"y":0.2,"width":0.25,"height":0.4}},"next_step":"将主体右移到右侧三分之一线","recheck":"对照主体与右侧留白的比例"}]}`
	case "lighting":
		return `{"dimension":"lighting","verdict":"pass","strengths":[{"dimension":"lighting","title":"光影自然","reason":"光源方向一致"}]}`
	case "color":
		return `{"dimension":"color","verdict":"concern","issues":[{"id":"color-1","dimension":"color","severity":"minor","title":"肤色略偏冷","reason":"肤色偏冷，但证据有限","evidence":"insufficient","location":{"scope":"box","box":{"x":0.2,"y":0.2,"width":0.1,"height":0.1}},"next_step":"校准屏幕后再确认肤色","recheck":"用标准色域屏幕对比肤色"}]}`
	case "subject":
		return `{"dimension":"subject","verdict":"fail","issues":[{"id":"subj-1","dimension":"subject","severity":"critical","title":"手部结构错误","reason":"右手出现多余手指","evidence":"strong","location":{"scope":"box","box":{"x":0.6,"y":0.55,"width":0.15,"height":0.2}},"next_step":"局部重绘右手","recheck":"放大右手逐指核对"}]}`
	case "integrity":
		return `{"dimension":"integrity","verdict":"pass","strengths":[{"dimension":"integrity","title":"边缘完整","reason":"未见明显伪影"}]}`
	}
	return ""
}

func newHTTPCritiqueService(t *testing.T) (*Handler, *store.S, *httpSource, *httpTasks) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "critique-http.db")+"?_pragma=busy_timeout(15000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.New(store.Deps{DB: wrapped, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutRubric(ctx, rubric.Default()); err != nil {
		t.Fatal(err)
	}
	source := &httpSource{current: "3", inputs: map[string][]api.ReviewInput{
		"3": {{ID: "av-3", Kind: "image", Version: "3", Fingerprint: "content-3", ContentType: "image/png"}},
		"4": {{ID: "av-4", Kind: "image", Version: "4", Fingerprint: "content-4", ContentType: "image/png"}},
	}}
	auth := &httpAuthorizer{}
	tasks := &httpTasks{byID: map[string]*httpTask{}}
	seq := 0
	svc, err := review.New(review.Deps{
		Store: st, Source: source, Authorizer: auth, Steps: tasks,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("http-%d", seq), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Deps{Service: svc, Principal: func(r *http.Request) (api.Caller, error) {
		user := r.Header.Get("X-User")
		if user == "" {
			return api.Caller{}, errors.New("no session")
		}
		return api.Caller{UserID: user}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return h, st, source, tasks
}

func driveHTTPReview(t *testing.T, h *Handler, tasks *httpTasks, view api.ReviewView) api.ReviewView {
	t.Helper()
	for round := 0; round < 4; round++ {
		for _, step := range view.Steps {
			if step.Status != api.StepSubmitted {
				continue
			}
			if step.Kind == api.StepKindScene {
				tasks.complete(step.TaskID, httpScene)
			} else {
				tasks.complete(step.TaskID, httpDimension(step.Dimension))
			}
		}
		rec := doRequest(h, http.MethodGet, "/api/critique/reviews/"+view.Review.ID, "u1", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("progress status=%d body=%s", rec.Code, rec.Body.String())
		}
		var next api.ReviewView
		if err := json.Unmarshal(rec.Body.Bytes(), &next); err != nil {
			t.Fatalf("decode progress: %v", err)
		}
		view = next
		if view.Review.Status == api.ReviewSucceeded {
			return view
		}
	}
	t.Fatalf("HTTP review did not finish: %q", view.Review.Status)
	return view
}

func TestHTTP_RealStoreAndStateMachineCritiqueFlow(t *testing.T) {
	h, st, source, tasks := newHTTPCritiqueService(t)
	body := `{"source":{"scope":{"type":"asset","id":"asset-1"},"object_id":"asset-1","kind":"image"},` +
		`"intent":{"goal":"让主体更突出"},"idempotency_key":"http-1","max_charge_microcredits":500}`
	rec := doRequest(h, http.MethodPost, "/api/critique/reviews", "u1", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status=%d body=%s", rec.Code, rec.Body.String())
	}
	var view api.ReviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Review.Status != api.ReviewRunning || len(view.Steps) != 1 || view.Review.Source.Version != "3" {
		t.Fatalf("started view = %+v steps=%d", view.Review, len(view.Steps))
	}
	view = driveHTTPReview(t, h, tasks, view)
	if view.Report == nil || view.Review.Status != api.ReviewSucceeded || view.StepsDone != 6 {
		t.Fatalf("final view = %+v report=%v", view.Review, view.Report != nil)
	}
	if view.Report.ID != "critique-report-"+view.Review.ID || view.Report.Stale || view.Report.Version != 1 {
		t.Fatalf("report view = %q v%d stale=%v", view.Report.ID, view.Report.Version, view.Report.Stale)
	}
	// GET report and history over the real store.
	if rec := doRequest(h, http.MethodGet, "/api/critique/reports/"+view.Report.ID, "u1", ""); rec.Code != http.StatusOK {
		t.Fatalf("get report status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/critique/reports?scope_type=asset&scope_id=asset-1&object_id=asset-1", "u1", "")
	var hist struct {
		Items []api.ReportView `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &hist) != nil || len(hist.Items) != 1 ||
		hist.Items[0].ID != view.Report.ID {
		t.Fatalf("history status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Cross-account reads are refused (not found) by the owner-scoped store.
	if rec := doRequest(h, http.MethodGet, "/api/critique/reports/"+view.Report.ID, "u2", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign get report status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/critique/reviews/"+view.Review.ID, "u2", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign get review status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Source version changes: old report reads stale, rereview appends v2.
	source.current = "4"
	rec = doRequest(h, http.MethodGet, "/api/critique/reports/"+view.Report.ID, "u1", "")
	var stale api.ReportView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &stale) != nil || !stale.Stale {
		t.Fatalf("stale report status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodPost, "/api/critique/reports/"+view.Report.ID+"/recheck", "u1", `{"idempotency_key":"http-2"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("recheck status=%d body=%s", rec.Code, rec.Body.String())
	}
	var second api.ReviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if second.Review.Source.Version != "4" {
		t.Fatalf("recheck source version = %q", second.Review.Source.Version)
	}
	second = driveHTTPReview(t, h, tasks, second)
	if second.Report == nil || second.Report.Version != 2 {
		t.Fatalf("second report = %+v", second.Report)
	}
	rec = doRequest(h, http.MethodGet, "/api/critique/reports/"+view.Report.ID, "u1", "")
	var old api.ReportView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &old) != nil || old.Status != api.ReportSuperseded {
		t.Fatalf("old report after rereview status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Cancel through HTTP stops a new review before its dimension steps exist.
	rec = doRequest(h, http.MethodPost, "/api/critique/reviews", "u1",
		`{"source":{"scope":{"type":"asset","id":"asset-1"},"object_id":"asset-1","kind":"image"},"intent":{},"idempotency_key":"http-3"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("third start status=%d body=%s", rec.Code, rec.Body.String())
	}
	var third api.ReviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &third); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodPost, "/api/critique/reviews/"+third.Review.ID+"/cancel", "u1", "")
	var canceled api.ReviewView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &canceled) != nil ||
		canceled.Review.Status != api.ReviewCanceled {
		t.Fatalf("cancel status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Persisted store shows exactly the two report versions (count unchanged by cancel).
	reports, err := st.ListReports(context.Background(), api.Caller{UserID: "u1"}, api.SourceRef{
		Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1", Kind: api.SourceKindImage})
	if err != nil || len(reports) != 2 {
		t.Fatalf("persisted reports = %d err=%v", len(reports), err)
	}
}
