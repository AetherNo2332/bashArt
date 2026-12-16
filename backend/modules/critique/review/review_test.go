package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/report"
	"bashart/backend/modules/critique/rubric"
)

const validSceneJSON = `{"scene":"portrait","confidence":0.9,"reason":"人物主体清晰，姿态是画面核心"}`

func validDimensionJSON(dimension string) string {
	switch dimension {
	case "composition":
		return `{"dimension":"composition","verdict":"concern","summary":"主体偏左","strengths":[{"dimension":"composition","title":"层次清楚","reason":"前景与背景层次可辨"}],"issues":[{"id":"comp-1","dimension":"composition","severity":"major","title":"主体偏左","reason":"主体贴近左边缘，右侧留白过大","evidence":"strong","location":{"scope":"box","box":{"x":0.05,"y":0.2,"width":0.25,"height":0.4}},"next_step":"将主体右移到右侧三分之一线","recheck":"对照主体与右侧留白的比例"}]}`
	case "lighting":
		return `{"dimension":"lighting","verdict":"pass","strengths":[{"dimension":"lighting","title":"光影自然","reason":"光源方向一致，暗部保留细节"}]}`
	case "color":
		return `{"dimension":"color","verdict":"concern","issues":[{"id":"color-1","dimension":"color","severity":"minor","title":"肤色略偏冷","reason":"肤色偏冷，但当前屏幕色彩未经校准，证据不足","evidence":"insufficient","location":{"scope":"box","box":{"x":0.2,"y":0.2,"width":0.1,"height":0.1}},"next_step":"在标准色域屏幕校准后再确认肤色","recheck":"用标准色域屏幕对比肤色"}]}`
	case "subject":
		return `{"dimension":"subject","verdict":"fail","issues":[{"id":"subj-1","dimension":"subject","severity":"critical","title":"手部结构错误","reason":"右手出现多余手指","evidence":"strong","location":{"scope":"box","box":{"x":0.6,"y":0.55,"width":0.15,"height":0.2}},"next_step":"局部重绘右手并保持五指结构","recheck":"放大右手逐指核对数量与关节"}]}`
	case "integrity":
		return `{"dimension":"integrity","verdict":"pass","strengths":[{"dimension":"integrity","title":"边缘完整","reason":"未见明显伪影或意外文字"}]}`
	}
	return ""
}

type fakeSource struct {
	mu       sync.Mutex
	current  string
	versions map[string][]api.ReviewInput
	err      error
	calls    int
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		current: "3",
		versions: map[string][]api.ReviewInput{
			"3": {{ID: "av-3", Kind: "image", Version: "3", Fingerprint: "content-3", ContentType: "image/png"}},
			"4": {{ID: "av-4", Kind: "image", Version: "4", Fingerprint: "content-4", ContentType: "image/png"}},
		},
	}
}

func (f *fakeSource) setCurrent(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = version
}

func (f *fakeSource) ReviewSnapshot(ctx context.Context, caller api.Caller, source api.SourceRef) (api.ReviewSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return api.ReviewSnapshot{}, f.err
	}
	if source.ObjectID != "asset-1" || source.Scope.ID != "asset-1" {
		return api.ReviewSnapshot{}, api.ErrNotFound
	}
	version := source.Version
	if version == "" {
		version = f.current
	}
	inputs, ok := f.versions[version]
	if !ok {
		return api.ReviewSnapshot{}, api.ErrNotFound
	}
	return api.ReviewSnapshot{
		Source:           api.SourceRef{Scope: source.Scope, ObjectID: source.ObjectID, Version: version, Kind: source.Kind},
		Inputs:           append([]api.ReviewInput(nil), inputs...),
		InputFingerprint: api.FingerprintInputs(inputs),
	}, nil
}

type fakeAuthorizer struct {
	mu        sync.Mutex
	denied    bool
	denyWrite bool
	calls     []string
}

func (f *fakeAuthorizer) Authorize(ctx context.Context, caller api.Caller, action string, target api.AuthTarget) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, action+":"+target.Scope.ID+":"+caller.UserID)
	if f.denied || caller.UserID != "u1" || (f.denyWrite && action == api.ActionWrite) {
		return api.ErrDenied
	}
	return nil
}

type fakeTask struct {
	id                   string
	submission           api.StepSubmission
	status               string
	result               []byte
	errorText            string
	cancelCalls          int
	cancelRequested      bool
	providerCancelStatus string
}

type fakeTasks struct {
	mu           sync.Mutex
	next         int
	byID         map[string]*fakeTask
	byKey        map[string]string
	submitErr    error
	submitCall   int
	aStyleCancel bool // mimic capability/task CancelTask: a running task gets a cancel request only
}

func newFakeTasks() *fakeTasks {
	return &fakeTasks{byID: map[string]*fakeTask{}, byKey: map[string]string{}}
}

func (f *fakeTasks) SubmitStep(ctx context.Context, caller api.Caller, submission api.StepSubmission) (api.StepHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitCall++
	if f.submitErr != nil {
		return api.StepHandle{}, f.submitErr
	}
	if id, ok := f.byKey[submission.IdempotencyKey]; ok {
		return api.StepHandle{TaskID: id, Status: f.byID[id].status, Replayed: true}, nil
	}
	f.next++
	id := fmt.Sprintf("task-%d", f.next)
	f.byID[id] = &fakeTask{id: id, submission: submission, status: api.TaskQueued}
	f.byKey[submission.IdempotencyKey] = id
	return api.StepHandle{TaskID: id, Status: api.TaskQueued}, nil
}

func (f *fakeTasks) StepState(ctx context.Context, caller api.Caller, taskID string) (api.StepState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.byID[taskID]
	if !ok {
		return api.StepState{}, fmt.Errorf("task %q not found", taskID)
	}
	return api.StepState{TaskID: task.id, Status: task.status, Result: append([]byte(nil), task.result...),
		CancelRequested: task.cancelRequested, ProviderCancelStatus: task.providerCancelStatus}, nil
}

func (f *fakeTasks) CancelStep(ctx context.Context, caller api.Caller, taskID string) (api.StepCancelResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.byID[taskID]
	if !ok {
		return api.StepCancelResult{}, fmt.Errorf("task %q not found", taskID)
	}
	task.cancelCalls++
	if f.aStyleCancel {
		switch task.status {
		case api.TaskQueued:
			task.status = api.TaskCanceled
			task.cancelRequested = true
			return api.StepCancelResult{Canceled: true, Status: api.TaskCanceled, CancelRequested: true}, nil
		case api.TaskRunning:
			task.cancelRequested = true
			task.providerCancelStatus = "requested"
			return api.StepCancelResult{Canceled: false, Status: api.TaskRunning, CancelRequested: true,
				ProviderCancelStatus: "requested"}, nil
		}
		return api.StepCancelResult{Canceled: false, Status: task.status, CancelRequested: task.cancelRequested,
			ProviderCancelStatus: task.providerCancelStatus}, nil
	}
	if task.status == api.TaskQueued || task.status == api.TaskRunning {
		task.status = api.TaskCanceled
		return api.StepCancelResult{Canceled: true, Status: api.TaskCanceled}, nil
	}
	return api.StepCancelResult{Canceled: false, Status: task.status}, nil
}

func (f *fakeTasks) running(taskID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[taskID].status = api.TaskRunning
}

func (f *fakeTasks) taskState(taskID string) api.StepState {
	f.mu.Lock()
	defer f.mu.Unlock()
	task := f.byID[taskID]
	return api.StepState{TaskID: task.id, Status: task.status, CancelRequested: task.cancelRequested,
		ProviderCancelStatus: task.providerCancelStatus}
}

func (f *fakeTasks) complete(taskID, raw string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task := f.byID[taskID]
	task.status = api.TaskSucceeded
	task.result = []byte(raw)
}

func (f *fakeTasks) fail(taskID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task := f.byID[taskID]
	task.status = api.TaskFailed
	task.errorText = "upstream failure"
}

func (f *fakeTasks) createdCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.byID)
}

func (f *fakeTasks) task(taskID string) *fakeTask {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID[taskID]
}

type fixture struct {
	t      *testing.T
	svc    *T
	store  *memStore
	source *fakeSource
	auth   *fakeAuthorizer
	tasks  *fakeTasks
	now    time.Time
	seq    int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fx := &fixture{t: t, now: time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC),
		source: newFakeSource(), auth: &fakeAuthorizer{}, tasks: newFakeTasks()}
	st := newMemStore(func() time.Time { return fx.now })
	fx.store = st
	if err := st.PutRubric(context.Background(), rubric.Default()); err != nil {
		t.Fatal(err)
	}
	nowFn := func() time.Time { return fx.now }
	idFn := func() (string, error) {
		fx.seq++
		return fmt.Sprintf("id-%d", fx.seq), nil
	}
	svc, err := New(Deps{Store: st, Source: fx.source, Authorizer: fx.auth, Steps: fx.tasks, Now: nowFn, NewID: idFn})
	if err != nil {
		t.Fatal(err)
	}
	fx.svc = svc
	return fx
}

func (fx *fixture) caller() api.Caller { return api.Caller{UserID: "u1"} }

func assetSource(version string) api.SourceRef {
	return api.SourceRef{
		Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1",
		Version: version, Kind: api.SourceKindImage,
	}
}

func (fx *fixture) start(key string) api.ReviewView {
	fx.t.Helper()
	view, err := fx.svc.StartReview(context.Background(), fx.caller(), api.StartReviewRequest{
		Source: assetSource(""), Intent: api.ReviewIntent{Goal: "让主体更突出"},
		IdempotencyKey: key, MaxChargeMicrocredits: 500,
	})
	if err != nil {
		fx.t.Fatalf("start review: %v", err)
	}
	return view
}

// drive completes every currently submitted fake task with the valid fixed
// sample and syncs until the review succeeds.
func (fx *fixture) drive(view api.ReviewView) api.ReviewView {
	fx.t.Helper()
	for i := 0; i < 4; i++ {
		for _, step := range view.Steps {
			if step.Status != api.StepSubmitted {
				continue
			}
			if step.Kind == api.StepKindScene {
				fx.tasks.complete(step.TaskID, validSceneJSON)
			} else {
				fx.tasks.complete(step.TaskID, validDimensionJSON(step.Dimension))
			}
		}
		next, err := fx.svc.SyncReview(context.Background(), fx.caller(), view.Review.ID)
		if err != nil {
			fx.t.Fatalf("sync review: %v", err)
		}
		view = next
		if view.Review.Status == api.ReviewSucceeded {
			return view
		}
	}
	fx.t.Fatalf("review did not finish: status=%q steps=%d", view.Review.Status, len(view.Steps))
	return view
}

func TestReview_HappyPathVersionedHistoryAndStaleness(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("req-1")
	if view.Review.Status != api.ReviewRunning || view.StepsTotal != 1 || len(view.Steps) != 1 {
		t.Fatalf("after start: status=%q total=%d steps=%d", view.Review.Status, view.StepsTotal, len(view.Steps))
	}
	if view.Review.Source.Version != "3" || view.Review.InputFingerprint != api.FingerprintInputs(fx.source.versions["3"]) {
		t.Fatalf("pin = %+v", view.Review)
	}
	sceneStep := view.Steps[0]
	if sceneStep.Kind != api.StepKindScene || sceneStep.Status != api.StepSubmitted || sceneStep.TaskID == "" ||
		sceneStep.BudgetMicrocredits != 500 || sceneStep.Attempt != 1 || sceneStep.InputFingerprint == "" ||
		sceneStep.InputJSON == "" {
		t.Fatalf("scene step = %+v", sceneStep)
	}
	var input api.StepInput
	if err := json.Unmarshal([]byte(sceneStep.InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	if len(input.References) != 1 || input.References[0].InputID != "av-3" || !strings.Contains(input.Prompt, "portrait") {
		t.Fatalf("scene input = %+v", input)
	}
	replay, err := fx.svc.StartReview(ctx, fx.caller(), api.StartReviewRequest{
		Source: assetSource(""), Intent: api.ReviewIntent{Goal: "让主体更突出"},
		IdempotencyKey: "req-1", MaxChargeMicrocredits: 500,
	})
	if err != nil || replay.Review.ID != view.Review.ID || fx.tasks.createdCount() != 1 {
		t.Fatalf("idempotent replay: id=%q err=%v tasks=%d", replay.Review.ID, err, fx.tasks.createdCount())
	}
	conflict := api.StartReviewRequest{
		Source: assetSource(""), Intent: api.ReviewIntent{Goal: "换一个目标"}, IdempotencyKey: "req-1",
	}
	if _, err := fx.svc.StartReview(ctx, fx.caller(), conflict); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("reused key with different request = %v, want ErrConflict", err)
	}
	// Scene step result plans the five portrait dimensions.
	fx.tasks.complete(sceneStep.TaskID, validSceneJSON)
	view, err = fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Steps) != 6 || view.Review.Status != api.ReviewRunning {
		t.Fatalf("after scene: steps=%d status=%q", len(view.Steps), view.Review.Status)
	}
	submitted := 0
	for _, step := range view.Steps {
		if step.Kind == api.StepKindDimension {
			if step.Status != api.StepSubmitted || step.TaskID == "" || step.Seq < 2 {
				t.Fatalf("dimension step = %+v", step)
			}
			submitted++
		}
	}
	if submitted != 5 || fx.tasks.createdCount() != 6 {
		t.Fatalf("submitted=%d tasks=%d", submitted, fx.tasks.createdCount())
	}
	// Sync without any new task result must not submit anything again.
	again, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || fx.tasks.createdCount() != 6 || len(again.Steps) != 6 {
		t.Fatalf("steady sync: err=%v tasks=%d", err, fx.tasks.createdCount())
	}
	final := fx.drive(view)
	if final.Review.Status != api.ReviewSucceeded || final.Review.ReportID == "" || final.Report == nil {
		t.Fatalf("final view = %+v", final.Review)
	}
	if final.StepsDone != 6 || final.StepsTotal != 6 {
		t.Fatalf("progress = %d/%d", final.StepsDone, final.StepsTotal)
	}
	if final.Report.Stale || final.Report.Status != api.ReportCurrent || final.Report.Version != 1 {
		t.Fatalf("report view = %+v stale=%v", final.Report.CritiqueReport, final.Report.Stale)
	}
	// Repeating SyncReview on the succeeded review must not append another
	// report version: one review job owns one deterministic report identity.
	if repeat, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID); err != nil || repeat.Report == nil ||
		repeat.Report.ID != final.Report.ID || repeat.Report.Version != 1 {
		t.Fatalf("repeated sync changed report: %+v err=%v", repeat.Report, err)
	}
	if afterRepeat, err := fx.svc.ListReports(ctx, fx.caller(), assetSource("")); err != nil || len(afterRepeat) != 1 {
		t.Fatalf("repeated sync appended a report version: %d err=%v", len(afterRepeat), err)
	}
	payload, err := report.Unmarshal(final.Report.Payload)
	if err != nil {
		t.Fatalf("stored payload invalid: %v", err)
	}
	wantOrder := []string{"subj-1", "comp-1", "color-1"}
	if len(payload.PriorityIssues) != len(wantOrder) {
		t.Fatalf("priority issues = %d", len(payload.PriorityIssues))
	}
	for i, id := range wantOrder {
		if payload.PriorityIssues[i].ID != id {
			t.Fatalf("priority[%d] = %q, want %q", i, payload.PriorityIssues[i].ID, id)
		}
	}
	if payload.Summary.Verdict != api.ReportVerdictWeak || payload.Summary.CriticalCount != 1 ||
		payload.Summary.MajorCount != 1 || payload.Summary.MinorCount != 1 {
		t.Fatalf("summary = %+v", payload.Summary)
	}
	if payload.PriorityIssues[2].Location.Scope != api.LocationGlobal || payload.PriorityIssues[2].Location.Box != nil {
		t.Fatalf("insufficient evidence not downgraded: %+v", payload.PriorityIssues[2].Location)
	}
	if len(payload.Suggestions) != 3 || len(payload.Strengths) == 0 {
		t.Fatalf("suggestions=%d strengths=%d", len(payload.Suggestions), len(payload.Strengths))
	}
	// The persisted progress view is available without any task or source IO.
	refresh, err := fx.svc.GetReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || refresh.Review.ReportID != final.Report.ID || len(refresh.Steps) != 6 {
		t.Fatalf("refresh view = %+v err=%v", refresh.Review, err)
	}
	reportView, err := fx.svc.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || reportView.Stale || reportView.ID != final.Report.ID {
		t.Fatalf("get report = %+v err=%v", reportView, err)
	}
	history, err := fx.svc.ListReports(ctx, fx.caller(), assetSource(""))
	if err != nil || len(history) != 1 || history[0].ID != final.Report.ID {
		t.Fatalf("history = %+v err=%v", history, err)
	}
	// Source version and input fingerprint changed: old report stays readable
	// and becomes stale.
	fx.source.setCurrent("4")
	stale, err := fx.svc.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || !stale.Stale {
		t.Fatalf("stale report = %+v err=%v", stale, err)
	}
	joined := strings.Join(stale.StaleReasons, ",")
	if !strings.Contains(joined, "source_version_changed") || !strings.Contains(joined, "input_changed") {
		t.Fatalf("stale reasons = %v", stale.StaleReasons)
	}
	// Rereview pins the current version and appends report version 2; the old
	// report is superseded but its payload is untouched.
	rereview, err := fx.svc.Rereview(ctx, fx.caller(), final.Report.ID, "req-2")
	if err != nil {
		t.Fatalf("rereview: %v", err)
	}
	if rereview.Review.Source.Version != "4" || rereview.Review.ID == view.Review.ID {
		t.Fatalf("rereview pin = %+v", rereview.Review)
	}
	final2 := fx.drive(rereview)
	if final2.Review.Status != api.ReviewSucceeded || final2.Report == nil || final2.Report.Version != 2 {
		t.Fatalf("second review = %+v report=%+v", final2.Review, final2.Report)
	}
	if final2.Report.ID == final.Report.ID {
		t.Fatal("rereview must append a new report id/version")
	}
	oldReport, err := fx.svc.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || oldReport.Status != api.ReportSuperseded || string(oldReport.Payload) != string(final.Report.Payload) {
		t.Fatalf("old report after rereview = %+v err=%v", oldReport.CritiqueReport, err)
	}
	all, err := fx.svc.ListReports(ctx, fx.caller(), assetSource(""))
	if err != nil || len(all) != 2 || all[0].Version != 2 || all[0].Status != api.ReportCurrent ||
		all[1].Version != 1 || all[1].Status != api.ReportSuperseded {
		t.Fatalf("history after rereview = %+v err=%v", all, err)
	}
	// Cross-account: every read and write is refused without leaking the job.
	other := api.Caller{UserID: "u2"}
	if _, err := fx.svc.GetReport(ctx, other, final.Report.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign get report = %v", err)
	}
	if _, err := fx.svc.GetReview(ctx, other, view.Review.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign get review = %v", err)
	}
	if _, err := fx.svc.CancelReview(ctx, other, view.Review.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign cancel = %v", err)
	}
}

func TestReview_MissingSourceOrDeniedNeverSubmitsTask(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	missing := fx.caller()
	_, err := fx.svc.StartReview(ctx, missing, api.StartReviewRequest{
		Source: api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-missing",
			Kind: api.SourceKindImage},
	})
	if !errors.Is(err, api.ErrSourceMissing) {
		t.Fatalf("missing source = %v, want ErrSourceMissing", err)
	}
	if fx.tasks.createdCount() != 0 || fx.tasks.submitCall != 0 {
		t.Fatalf("missing source submitted tasks: %d", fx.tasks.submitCall)
	}
	fx.auth.denied = true
	_, err = fx.svc.StartReview(ctx, fx.caller(), api.StartReviewRequest{Source: assetSource("")})
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied = %v, want ErrDenied", err)
	}
	if fx.tasks.submitCall != 0 {
		t.Fatalf("denied request submitted tasks: %d", fx.tasks.submitCall)
	}
	jobs, err := fx.store.ListJobs(ctx, fx.caller(), assetSource(""))
	if err != nil || len(jobs) != 0 {
		t.Fatalf("denied/missing left jobs: %+v err=%v", jobs, err)
	}
	fx.auth.denied = false
	canvasLike := api.SourceRef{Scope: api.ScopeRef{Type: "canvas", ID: "c1"}, ObjectID: "node-1",
		Kind: api.SourceKindImage}
	if _, err := fx.svc.StartReview(ctx, fx.caller(), api.StartReviewRequest{Source: canvasLike}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("canvas scope = %v, want ErrInvalid (non-canvas entry only)", err)
	}
	if fx.tasks.submitCall != 0 {
		t.Fatal("invalid scope submitted a task")
	}
}

func TestReview_InvalidOutputFailsReadablyAndRetryReusesSucceededSteps(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("retry-1")
	sceneStep := view.Steps[0]
	fx.tasks.complete(sceneStep.TaskID, `{"scene":"portrait","confidence":1.7,"reason":"x"}`)
	_, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if !errors.Is(err, api.ErrInvalidOutput) || !strings.Contains(err.Error(), "confidence") {
		t.Fatalf("invalid scene output err = %v, want readable ErrInvalidOutput", err)
	}
	failed, err := fx.svc.GetReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || failed.Review.Status != api.ReviewFailed || failed.Review.ErrorCode != api.ErrorCodeInvalidOutput {
		t.Fatalf("failed view = %+v err=%v", failed.Review, err)
	}
	if failed.Steps[0].Status != api.StepFailed || failed.Steps[0].ErrorCode != api.ErrorCodeInvalidOutput {
		t.Fatalf("failed step = %+v", failed.Steps[0])
	}
	// Retry the failed scene step: a fresh attempt key is used.
	retried, err := fx.svc.RetryReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Review.Status != api.ReviewRunning || retried.Steps[0].Status != api.StepSubmitted ||
		retried.Steps[0].Attempt != 2 || retried.Steps[0].TaskID == sceneStep.TaskID {
		t.Fatalf("retried step = %+v", retried.Steps[0])
	}
	if fx.tasks.createdCount() != 2 {
		t.Fatalf("tasks after first retry = %d, want 2", fx.tasks.createdCount())
	}
	// Drive to the dimension phase, then fail only lighting.
	fx.tasks.complete(retried.Steps[0].TaskID, validSceneJSON)
	view, err = fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || len(view.Steps) != 6 {
		t.Fatalf("after scene retry: steps=%d err=%v", len(view.Steps), err)
	}
	var lightingTask string
	var succeededTaskIDs = map[string]string{}
	for _, step := range view.Steps {
		if step.Kind != api.StepKindDimension {
			continue
		}
		if step.Dimension == "lighting" {
			lightingTask = step.TaskID
			fx.tasks.fail(step.TaskID)
			continue
		}
		fx.tasks.complete(step.TaskID, validDimensionJSON(step.Dimension))
		succeededTaskIDs[step.Dimension] = step.TaskID
	}
	view, err = fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("sync after lighting failure: %v", err)
	}
	if view.Review.Status != api.ReviewFailed || view.Review.ErrorCode != api.ErrorCodeStepFailed {
		t.Fatalf("after lighting failure: status=%q code=%q", view.Review.Status, view.Review.ErrorCode)
	}
	createdBeforeRetry := fx.tasks.createdCount()
	if createdBeforeRetry != 7 {
		t.Fatalf("tasks before retry = %d, want 7", createdBeforeRetry)
	}
	retried, err = fx.svc.RetryReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("second retry: %v", err)
	}
	if retried.Review.Status != api.ReviewRunning {
		t.Fatalf("status after retry = %q", retried.Review.Status)
	}
	if fx.tasks.createdCount() != createdBeforeRetry+1 {
		t.Fatalf("retry created %d tasks, want +1 (only the failed step)", fx.tasks.createdCount()-createdBeforeRetry)
	}
	for _, step := range retried.Steps {
		if step.Kind != api.StepKindDimension {
			continue
		}
		if step.Dimension == "lighting" {
			if step.Status != api.StepSubmitted || step.Attempt != 2 || step.TaskID == lightingTask {
				t.Fatalf("lighting retry step = %+v", step)
			}
			continue
		}
		if step.Status != api.StepSucceeded || step.TaskID != succeededTaskIDs[step.Dimension] {
			t.Fatalf("succeeded step %s was not reused: %+v", step.Dimension, step)
		}
	}
	final := fx.drive(retried)
	if final.Review.Status != api.ReviewSucceeded || final.Report == nil {
		t.Fatalf("final after retry = %+v", final.Review)
	}
	// A succeeded review cannot be retried again.
	if _, err := fx.svc.RetryReview(ctx, fx.caller(), view.Review.ID); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("retry of succeeded review = %v, want ErrConflict", err)
	}
}

func TestReview_CancelStopsDispatchAndReconcilesLateTask(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("cancel-1")
	sceneTask := view.Steps[0].TaskID
	canceled, err := fx.svc.CancelReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if canceled.Review.Status != api.ReviewCanceled || canceled.Steps[0].Status != api.StepCanceled {
		t.Fatalf("canceled view = %+v step=%+v", canceled.Review, canceled.Steps[0])
	}
	if fx.tasks.task(sceneTask).cancelCalls != 1 || fx.tasks.createdCount() != 1 {
		t.Fatalf("cancel task calls = %d created=%d", fx.tasks.task(sceneTask).cancelCalls, fx.tasks.createdCount())
	}
	// A late completed result never attaches to a new version nor dispatches a
	// dimension step after cancellation.
	fx.tasks.complete(sceneTask, validSceneJSON)
	after, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Review.Status != api.ReviewCanceled || len(after.Steps) != 1 || after.Report != nil ||
		fx.tasks.createdCount() != 1 {
		t.Fatalf("after late result: %+v steps=%d tasks=%d", after.Review, len(after.Steps), fx.tasks.createdCount())
	}
	// Idempotent cancel returns the same state.
	again, err := fx.svc.CancelReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || again.Review.Status != api.ReviewCanceled {
		t.Fatalf("second cancel = %+v err=%v", again.Review, err)
	}
	// Cancel after the dimension steps were submitted stops all of them.
	view2 := fx.start("cancel-2")
	fx.tasks.complete(view2.Steps[0].TaskID, validSceneJSON)
	view2, err = fx.svc.SyncReview(ctx, fx.caller(), view2.Review.ID)
	if err != nil || len(view2.Steps) != 6 {
		t.Fatalf("second review dims: %d err=%v", len(view2.Steps), err)
	}
	createdBefore := fx.tasks.createdCount()
	canceled2, err := fx.svc.CancelReview(ctx, fx.caller(), view2.Review.ID)
	if err != nil || canceled2.Review.Status != api.ReviewCanceled {
		t.Fatalf("cancel with dims = %+v err=%v", canceled2.Review, err)
	}
	canceledDims := 0
	for _, step := range canceled2.Steps {
		if step.Status == api.StepCanceled {
			if step.Kind == api.StepKindDimension {
				canceledDims++
			}
			continue
		}
		// The scene step had already succeeded before the cancel; its recorded
		// checkpoint stays as history while every waiting dimension is canceled.
		if step.Kind == api.StepKindScene && step.Status == api.StepSucceeded {
			continue
		}
		t.Fatalf("step not canceled: %+v", step)
	}
	if canceledDims != 5 {
		t.Fatalf("canceled dimension steps = %d, want 5", canceledDims)
	}
	if fx.tasks.createdCount() != createdBefore {
		t.Fatal("cancel dispatched new tasks")
	}
}

func TestReview_StaleVersionStopsPlanningAndLateResultsStayOnOriginalPin(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("stale-1")
	sceneTask := view.Steps[0].TaskID
	fx.source.setCurrent("4")
	fx.tasks.complete(sceneTask, validSceneJSON)
	stale, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stale.Review.Status != api.ReviewStale || stale.Review.ErrorCode != api.ErrorCodeStale {
		t.Fatalf("stale status = %q code = %q", stale.Review.Status, stale.Review.ErrorCode)
	}
	if len(stale.Steps) != 1 || stale.Steps[0].Status != api.StepSucceeded || stale.Steps[0].ResultJSON == "" {
		t.Fatalf("stale checkpoint = %+v", stale.Steps)
	}
	if stale.Report != nil || fx.tasks.createdCount() != 1 {
		t.Fatalf("stale review kept planning: report=%v tasks=%d", stale.Report != nil, fx.tasks.createdCount())
	}

	// A review whose dimension tasks were already submitted before the change
	// still attributes their late results to the original pinned version.
	fx2 := newFixture(t)
	view2 := fx2.start("stale-2")
	fx2.tasks.complete(view2.Steps[0].TaskID, validSceneJSON)
	view2, err = fx2.svc.SyncReview(ctx, fx2.caller(), view2.Review.ID)
	if err != nil || len(view2.Steps) != 6 {
		t.Fatalf("dims before stale: %d err=%v", len(view2.Steps), err)
	}
	tasksBefore := fx2.tasks.createdCount()
	fx2.source.setCurrent("4")
	for _, step := range view2.Steps {
		if step.Kind == api.StepKindScene {
			continue
		}
		fx2.tasks.complete(step.TaskID, validDimensionJSON(step.Dimension))
	}
	late, err := fx2.svc.SyncReview(ctx, fx2.caller(), view2.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if late.Review.Status != api.ReviewStale || late.Review.ReportID == "" || late.Report == nil {
		t.Fatalf("stale late result = status %q reportID %q report %v", late.Review.Status, late.Review.ReportID, late.Report != nil)
	}
	if late.Review.Source.Version != "3" || late.Report.Source.Version != "3" {
		t.Fatalf("late result attached to version %q report %q", late.Review.Source.Version, late.Report.Source.Version)
	}
	if !late.Report.Stale {
		t.Fatal("late report for the old pinned version must read as stale")
	}
	if fx2.tasks.createdCount() != tasksBefore {
		t.Fatal("stale review dispatched new tasks")
	}
	// Retry of a failed review is refused once the source version changed.
	fx3 := newFixture(t)
	view3 := fx3.start("stale-retry")
	fx3.tasks.complete(view3.Steps[0].TaskID, `{"scene":"moon","confidence":0.3,"reason":"x"}`)
	if _, err := fx3.svc.SyncReview(ctx, fx3.caller(), view3.Review.ID); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("expected invalid output, got %v", err)
	}
	fx3.source.setCurrent("4")
	if _, err := fx3.svc.RetryReview(ctx, fx3.caller(), view3.Review.ID); !errors.Is(err, api.ErrStale) {
		t.Fatalf("retry after version change = %v, want ErrStale", err)
	}
}

func TestReview_SubmitFailureKeepsStepPendingAndRetryUsesSameKey(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	fx.tasks.submitErr = errors.New("task intake down")
	_, err := fx.svc.StartReview(ctx, fx.caller(), api.StartReviewRequest{
		Source: assetSource(""), Intent: api.ReviewIntent{Goal: "g"}, IdempotencyKey: "down-1",
	})
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("submit failure = %v, want ErrUnavailable", err)
	}
	if fx.tasks.createdCount() != 0 {
		t.Fatal("failed submit created a task")
	}
	// The job and its pending scene step persisted; a refresh retries the same
	// step admission without creating a second job.
	jobs, err := fx.store.ListJobs(ctx, fx.caller(), assetSource(""))
	if err != nil || len(jobs) != 1 || jobs[0].Status != api.ReviewPending {
		t.Fatalf("persisted jobs after submit failure = %+v err=%v", jobs, err)
	}
	firstKey := jobs[0].ID
	fx.tasks.submitErr = nil
	retried, err := fx.svc.SyncReview(ctx, fx.caller(), firstKey)
	if err != nil || retried.Review.Status != api.ReviewRunning || len(retried.Steps) != 1 ||
		retried.Steps[0].Status != api.StepSubmitted {
		t.Fatalf("sync after submit recovery = %+v err=%v", retried.Review, err)
	}
	// Submitting the identical step submission again (same attempt key) maps to
	// the same task and never charges a second task.
	step := retried.Steps[0]
	submission := fx.tasks.task(step.TaskID).submission
	if submission.IdempotencyKey == "" || submission.StepID != step.ID {
		t.Fatalf("recorded submission = %+v", submission)
	}
	handle, err := fx.tasks.SubmitStep(ctx, fx.caller(), submission)
	if err != nil || handle.TaskID != step.TaskID || !handle.Replayed {
		t.Fatalf("idempotent step resubmit = %+v err=%v", handle, err)
	}
	if fx.tasks.createdCount() != 1 {
		t.Fatalf("idempotent resubmit created %d tasks", fx.tasks.createdCount())
	}
}

func TestReview_SourceUnavailableDuringSyncBlocksFurtherDispatch(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("unavailable-1")
	if fx.tasks.createdCount() != 1 {
		t.Fatalf("initial tasks = %d", fx.tasks.createdCount())
	}
	fx.tasks.complete(view.Steps[0].TaskID, validSceneJSON)
	fx.source.mu.Lock()
	fx.source.err = api.ErrNotFound
	fx.source.mu.Unlock()
	if _, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID); !errors.Is(err, api.ErrSourceMissing) {
		t.Fatalf("sync with unavailable source = %v, want ErrSourceMissing", err)
	}
	if fx.tasks.createdCount() != 1 {
		t.Fatalf("source unavailable dispatched new tasks: %d", fx.tasks.createdCount())
	}
	cur, err := fx.svc.GetReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Review.Status != api.ReviewRunning || len(cur.Steps) != 1 || cur.Steps[0].Status != api.StepSucceeded {
		t.Fatalf("after fail-closed sync: status=%q steps=%d", cur.Review.Status, len(cur.Steps))
	}
	// The scene checkpoint was reconciled before the source read failed; once
	// the source is readable again the next refresh plans the dimensions.
	fx.source.mu.Lock()
	fx.source.err = nil
	fx.source.mu.Unlock()
	recovered, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || len(recovered.Steps) != 6 {
		t.Fatalf("recovered sync: steps=%d err=%v", len(recovered.Steps), err)
	}
	if fx.tasks.createdCount() != 6 {
		t.Fatalf("recovered tasks = %d, want 6", fx.tasks.createdCount())
	}
}

// memStore is an in-memory api.Store double for the invariant-subpackage
// tests. It mirrors the store contract (owner scoping, append-only versions,
// revisioned CAS) without any database, HTTP or filesystem dependency.
type memStore struct {
	mu      sync.Mutex
	now     func() time.Time
	rubrics map[string]api.RubricVersion
	reports map[string]api.CritiqueReport
	jobs    map[string]api.ReviewJob
	steps   map[string]api.ReviewStep
}

func newMemStore(now func() time.Time) *memStore {
	return &memStore{now: now, rubrics: map[string]api.RubricVersion{}, reports: map[string]api.CritiqueReport{},
		jobs: map[string]api.ReviewJob{}, steps: map[string]api.ReviewStep{}}
}

func (m *memStore) PutRubric(ctx context.Context, rv api.RubricVersion) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(rv.Version) == "" || len(rv.Payload) == 0 || !json.Valid(rv.Payload) {
		return fmt.Errorf("%w: rubric version and valid payload are required", api.ErrInvalid)
	}
	if existing, ok := m.rubrics[rv.Version]; ok {
		if string(existing.Payload) != string(rv.Payload) {
			return fmt.Errorf("%w: rubric version already exists", api.ErrConflict)
		}
		return nil
	}
	if rv.CreatedAt.IsZero() {
		rv.CreatedAt = m.now().UTC()
	}
	m.rubrics[rv.Version] = rv
	return nil
}

func (m *memStore) GetRubric(ctx context.Context, version string) (api.RubricVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rv, ok := m.rubrics[version]
	if !ok {
		return api.RubricVersion{}, fmt.Errorf("%w: rubric %q", api.ErrRubricMissing, version)
	}
	return rv, nil
}

func memSameLineage(a, b api.CritiqueReport) bool {
	return a.OwnerUserID == b.OwnerUserID && a.Source.Scope == b.Source.Scope &&
		a.Source.ObjectID == b.Source.ObjectID
}

func memSameReportContent(existing, incoming api.CritiqueReport) bool {
	if existing.ID != incoming.ID || existing.OwnerUserID != incoming.OwnerUserID ||
		existing.Source != incoming.Source || existing.InputFingerprint != incoming.InputFingerprint ||
		existing.RubricVersion != incoming.RubricVersion || string(existing.Payload) != string(incoming.Payload) {
		return false
	}
	if incoming.Version != 0 && incoming.Version != existing.Version {
		return false
	}
	if !incoming.CreatedAt.IsZero() && !existing.CreatedAt.Equal(incoming.CreatedAt) {
		return false
	}
	return true
}

func (m *memStore) AppendReportVersion(ctx context.Context, report api.CritiqueReport) (api.CritiqueReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(report.ID) == "" || strings.TrimSpace(report.OwnerUserID) == "" ||
		strings.TrimSpace(report.Source.Scope.Type) == "" || strings.TrimSpace(report.Source.Scope.ID) == "" ||
		strings.TrimSpace(report.Source.ObjectID) == "" || strings.TrimSpace(report.Source.Version) == "" ||
		strings.TrimSpace(report.Source.Kind) == "" || strings.TrimSpace(report.InputFingerprint) == "" ||
		strings.TrimSpace(report.RubricVersion) == "" || len(report.Payload) == 0 || !json.Valid(report.Payload) ||
		report.Version < 0 {
		return api.CritiqueReport{}, fmt.Errorf("%w: invalid report", api.ErrInvalid)
	}
	if report.CreatedAt.IsZero() {
		report.CreatedAt = m.now().UTC()
	}
	if existing, ok := m.reports[report.ID]; ok {
		if existing.OwnerUserID != report.OwnerUserID || !memSameReportContent(existing, report) {
			return api.CritiqueReport{}, fmt.Errorf("%w: report %q already exists with different content", api.ErrConflict, report.ID)
		}
		return existing, nil
	}
	maxVersion := 0
	for _, r := range m.reports {
		if memSameLineage(r, report) && r.Version > maxVersion {
			maxVersion = r.Version
		}
	}
	next := maxVersion + 1
	if report.Version != 0 && report.Version != next {
		return api.CritiqueReport{}, fmt.Errorf("%w: report version %d is not the next version %d", api.ErrConflict, report.Version, next)
	}
	report.Version = next
	report.Status = api.ReportCurrent
	for id, r := range m.reports {
		if memSameLineage(r, report) && r.Status == api.ReportCurrent {
			r.Status = api.ReportSuperseded
			m.reports[id] = r
		}
	}
	m.reports[report.ID] = report
	return report, nil
}

func (m *memStore) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.CritiqueReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	report, ok := m.reports[reportID]
	if !ok || report.OwnerUserID != caller.UserID {
		return api.CritiqueReport{}, api.ErrNotFound
	}
	return report, nil
}

func (m *memStore) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.CritiqueReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []api.CritiqueReport{}
	for _, report := range m.reports {
		if report.OwnerUserID != caller.UserID || report.Source.Scope != source.Scope ||
			report.Source.ObjectID != source.ObjectID {
			continue
		}
		if source.Kind != "" && report.Source.Kind != source.Kind {
			continue
		}
		if source.Version != "" && report.Source.Version != source.Version {
			continue
		}
		out = append(out, report)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (m *memStore) CreateJob(ctx context.Context, job api.ReviewJob) (api.ReviewJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.jobs[job.ID]; ok {
		return api.ReviewJob{}, false, fmt.Errorf("%w: duplicate job id", api.ErrConflict)
	}
	if job.IdempotencyKey != "" {
		for _, existing := range m.jobs {
			if existing.OwnerUserID == job.OwnerUserID && existing.IdempotencyKey == job.IdempotencyKey {
				return existing, false, nil
			}
		}
	}
	if job.Revision == 0 {
		job.Revision = 1
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = m.now().UTC()
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = job.CreatedAt
	}
	m.jobs[job.ID] = job
	return job, true, nil
}

func (m *memStore) GetJob(ctx context.Context, caller api.Caller, jobID string) (api.ReviewJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok || job.OwnerUserID != caller.UserID {
		return api.ReviewJob{}, api.ErrNotFound
	}
	return job, nil
}

func (m *memStore) JobByRequestKey(ctx context.Context, ownerUserID, requestKey string) (api.ReviewJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if requestKey == "" {
		return api.ReviewJob{}, false, nil
	}
	for _, job := range m.jobs {
		if job.OwnerUserID == ownerUserID && job.IdempotencyKey == requestKey {
			return job, true, nil
		}
	}
	return api.ReviewJob{}, false, nil
}

func (m *memStore) JobByReportID(ctx context.Context, caller api.Caller, reportID string) (api.ReviewJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *api.ReviewJob
	for _, job := range m.jobs {
		if job.OwnerUserID == caller.UserID && job.ReportID == reportID {
			j := job
			if found == nil || j.CreatedAt.After(found.CreatedAt) || (j.CreatedAt.Equal(found.CreatedAt) && j.ID > found.ID) {
				found = &j
			}
		}
	}
	if found == nil {
		return api.ReviewJob{}, false, nil
	}
	return *found, true, nil
}

func (m *memStore) ListJobs(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []api.ReviewJob{}
	for _, job := range m.jobs {
		if job.OwnerUserID != caller.UserID || job.Source.Scope != source.Scope ||
			job.Source.ObjectID != source.ObjectID {
			continue
		}
		if source.Kind != "" && job.Source.Kind != source.Kind {
			continue
		}
		if source.Version != "" && job.Source.Version != source.Version {
			continue
		}
		out = append(out, job)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (m *memStore) UpdateJob(ctx context.Context, job api.ReviewJob, expectedRevision int64) (api.ReviewJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.jobs[job.ID]
	if !ok || existing.OwnerUserID != job.OwnerUserID {
		return api.ReviewJob{}, api.ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return api.ReviewJob{}, fmt.Errorf("%w: review job was modified", api.ErrConflict)
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = m.now().UTC()
	}
	job.Revision = expectedRevision + 1
	job.OwnerUserID = existing.OwnerUserID
	job.Source = existing.Source
	job.RequestHash = existing.RequestHash
	job.IdempotencyKey = existing.IdempotencyKey
	job.CreatedAt = existing.CreatedAt
	m.jobs[job.ID] = job
	return job, nil
}

func (m *memStore) InsertSteps(ctx context.Context, steps []api.ReviewStep) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, step := range steps {
		if _, ok := m.steps[step.ID]; ok {
			return fmt.Errorf("%w: duplicate step id", api.ErrConflict)
		}
		for _, existing := range m.steps {
			if existing.JobID == step.JobID && existing.Kind == step.Kind && existing.Dimension == step.Dimension {
				return fmt.Errorf("%w: duplicate step plan", api.ErrConflict)
			}
			if existing.OwnerUserID == step.OwnerUserID && existing.IdempotencyKey == step.IdempotencyKey {
				return fmt.Errorf("%w: duplicate step idempotency key", api.ErrConflict)
			}
		}
	}
	for _, step := range steps {
		if step.Revision == 0 {
			step.Revision = 1
		}
		if step.CreatedAt.IsZero() {
			step.CreatedAt = m.now().UTC()
		}
		if step.UpdatedAt.IsZero() {
			step.UpdatedAt = step.CreatedAt
		}
		m.steps[step.ID] = step
	}
	return nil
}

func (m *memStore) ListSteps(ctx context.Context, caller api.Caller, jobID string) ([]api.ReviewStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []api.ReviewStep{}
	for _, step := range m.steps {
		if step.JobID == jobID && step.OwnerUserID == caller.UserID {
			out = append(out, step)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *memStore) UpdateStep(ctx context.Context, step api.ReviewStep, expectedRevision int64) (api.ReviewStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.steps[step.ID]
	if !ok || existing.OwnerUserID != step.OwnerUserID {
		return api.ReviewStep{}, api.ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return api.ReviewStep{}, fmt.Errorf("%w: review step was modified", api.ErrConflict)
	}
	if step.UpdatedAt.IsZero() {
		step.UpdatedAt = m.now().UTC()
	}
	step.Revision = expectedRevision + 1
	step.JobID = existing.JobID
	step.OwnerUserID = existing.OwnerUserID
	step.CreatedAt = existing.CreatedAt
	m.steps[step.ID] = step
	return step, nil
}

func TestReview_ACancelSemanticsKeepRunningStepSubmittedAndNeverDispatchNext(t *testing.T) {
	fx := newFixture(t)
	fx.tasks.aStyleCancel = true
	ctx := context.Background()
	view := fx.start("a-cancel-1")
	sceneTask := view.Steps[0].TaskID
	fx.tasks.running(sceneTask)
	canceled, err := fx.svc.CancelReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Final A CancelTask answers running + cancel_requested for a live lease:
	// the task is not terminal yet, so the step must stay submitted.
	if canceled.Review.Status != api.ReviewCanceled || len(canceled.Steps) != 1 ||
		canceled.Steps[0].Status != api.StepSubmitted {
		t.Fatalf("after cancel request: job=%q steps=%+v", canceled.Review.Status, canceled.Steps)
	}
	state := fx.tasks.taskState(sceneTask)
	if !state.CancelRequested || state.ProviderCancelStatus != "requested" {
		t.Fatalf("cancel request state = %+v", state)
	}
	same, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if same.Review.Status != api.ReviewCanceled || len(same.Steps) != 1 ||
		same.Steps[0].Status != api.StepSubmitted || same.Report != nil || fx.tasks.createdCount() != 1 {
		t.Fatalf("sync during cancel request: status=%q steps=%d tasks=%d", same.Review.Status, len(same.Steps), fx.tasks.createdCount())
	}
	// A late success after cancel stays on the original canceled job as a
	// checkpoint only: no dimension planning, no report aggregation, no task.
	fx.tasks.complete(sceneTask, validSceneJSON)
	late, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if late.Review.Status != api.ReviewCanceled || len(late.Steps) != 1 ||
		late.Steps[0].Status != api.StepSucceeded || late.Steps[0].ResultJSON == "" ||
		late.Report != nil || fx.tasks.createdCount() != 1 {
		t.Fatalf("late result after cancel: status=%q steps=%+v tasks=%d", late.Review.Status, late.Steps, fx.tasks.createdCount())
	}
	again, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || again.Review.Status != api.ReviewCanceled || len(again.Steps) != 1 || fx.tasks.createdCount() != 1 {
		t.Fatalf("repeat sync after late result: %+v err=%v", again.Review, err)
	}
}

func TestReview_CancelAfterTaskSucceededRecordsCheckpointButNeverPlansNext(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("cancel-done-1")
	fx.tasks.complete(view.Steps[0].TaskID, validSceneJSON)
	canceled, err := fx.svc.CancelReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatal(err)
	}
	if canceled.Review.Status != api.ReviewCanceled || len(canceled.Steps) != 1 ||
		canceled.Steps[0].Status != api.StepSucceeded || canceled.Report != nil || fx.tasks.createdCount() != 1 {
		t.Fatalf("cancel after completed task: status=%q steps=%+v tasks=%d", canceled.Review.Status, canceled.Steps, fx.tasks.createdCount())
	}
	after, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil || len(after.Steps) != 1 || after.Report != nil || fx.tasks.createdCount() != 1 {
		t.Fatalf("sync after canceled completed task: steps=%d err=%v", len(after.Steps), err)
	}
}

func TestReview_ReportReadStillRequiresSourceReadPermission(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	final := fx.drive(fx.start("perm-1"))
	if final.Report == nil {
		t.Fatal("review produced no report")
	}
	fx.auth.denied = true
	if _, err := fx.svc.GetReport(ctx, fx.caller(), final.Report.ID); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied GetReport = %v, want ErrDenied", err)
	}
	if _, err := fx.svc.ListReports(ctx, fx.caller(), assetSource("")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied ListReports = %v, want ErrDenied", err)
	}
	if _, err := fx.svc.GetReview(ctx, fx.caller(), final.Review.ID); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied GetReview = %v, want ErrDenied", err)
	}
	if _, err := fx.svc.Rereview(ctx, fx.caller(), final.Report.ID, "perm-2"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied Rereview = %v, want ErrDenied", err)
	}
	if fx.tasks.createdCount() != 6 {
		t.Fatalf("denied rereview submitted tasks: %d", fx.tasks.createdCount())
	}
	fx.auth.denied = false
	view, err := fx.svc.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || view.ID != final.Report.ID {
		t.Fatalf("GetReport after permission restored = %+v err=%v", view, err)
	}
}

func TestReview_WriteDeniedBetweenStepsBlocksPaidDispatch(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	view := fx.start("deny-mid-1")
	sceneTask := view.Steps[0].TaskID
	fx.tasks.complete(sceneTask, validSceneJSON)
	// Read stays allowed, but the write authorization is revoked before the
	// dimension steps are dispatched: planning may record pending steps, yet
	// no paid task may be submitted while the write check fails.
	fx.auth.denyWrite = true
	if _, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("sync with revoked write = %v, want ErrDenied", err)
	}
	if fx.tasks.createdCount() != 1 {
		t.Fatalf("write-denied sync submitted paid tasks: %d", fx.tasks.createdCount())
	}
	blocked, err := fx.svc.GetReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("read while write denied: %v", err)
	}
	pendingDims := 0
	for _, step := range blocked.Steps {
		if step.Kind == api.StepKindDimension {
			if step.Status != api.StepPending || step.TaskID != "" {
				t.Fatalf("write-denied dimension step = %+v", step)
			}
			pendingDims++
		}
	}
	if pendingDims != 5 || len(blocked.Steps) != 6 || blocked.Review.ReportID != "" {
		t.Fatalf("write-denied view: dims=%d steps=%d report=%q", pendingDims, len(blocked.Steps), blocked.Review.ReportID)
	}
	// Authorization restored: the same pending steps dispatch and the review
	// completes normally (no duplicate or lost step).
	fx.auth.denyWrite = false
	resumed, err := fx.svc.SyncReview(ctx, fx.caller(), view.Review.ID)
	if err != nil {
		t.Fatalf("resumed sync: %v", err)
	}
	if fx.tasks.createdCount() != 6 {
		t.Fatalf("resumed dispatch tasks = %d, want 6", fx.tasks.createdCount())
	}
	final := fx.drive(resumed)
	if final.Review.Status != api.ReviewSucceeded || final.Report == nil {
		t.Fatalf("final after write restored = %+v", final.Review)
	}
}

func TestReview_ActiveRubricVersionChangeInvalidatesOldReportAndNewReviewsUseIt(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	final := fx.drive(fx.start("rubric-v1"))
	if final.Report == nil || final.Report.RubricVersion != api.DefaultRubricVersion {
		t.Fatalf("v1 report = %+v", final.Report)
	}
	// Store an immutable v2 rubric with the same shape, then start a fresh
	// service whose active rubric version is v2 over the same store.
	base, err := rubric.ParseVersion(rubric.Default())
	if err != nil {
		t.Fatal(err)
	}
	base.Version = "critique-rubric/v2"
	payload, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.store.PutRubric(ctx, api.RubricVersion{Version: "critique-rubric/v2", Payload: payload}); err != nil {
		t.Fatal(err)
	}
	seq := fx.seq
	v2, err := New(Deps{
		Store: fx.store, Source: fx.source, Authorizer: fx.auth, Steps: fx.tasks,
		Now: func() time.Time { return fx.now },
		NewID: func() (string, error) {
			seq++
			return fmt.Sprintf("id-%d", seq), nil
		},
		RubricVersion: "critique-rubric/v2",
	})
	if err != nil {
		t.Fatal(err)
	}
	stale, err := v2.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || !stale.Stale {
		t.Fatalf("old report with active rubric v2 = stale %v err=%v", stale.Stale, err)
	}
	found := false
	for _, reason := range stale.StaleReasons {
		if reason == "rubric_changed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stale reasons = %v, want rubric_changed", stale.StaleReasons)
	}
	// A new review defaults to the active v2 rubric; the old v1 report stays
	// readable and is superseded when the v2 report version is appended.
	started, err := v2.StartReview(ctx, fx.caller(), api.StartReviewRequest{
		Source: assetSource(""), Intent: api.ReviewIntent{Goal: "按新规则重评"}, IdempotencyKey: "rubric-v2-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if started.Review.RubricVersion != "critique-rubric/v2" {
		t.Fatalf("new review rubric = %q", started.Review.RubricVersion)
	}
	fx.svc = v2
	finished := fx.drive(started)
	if finished.Report == nil || finished.Report.Version != 2 || finished.Report.RubricVersion != "critique-rubric/v2" {
		t.Fatalf("v2 review report = %+v", finished.Report)
	}
	old, err := v2.GetReport(ctx, fx.caller(), final.Report.ID)
	if err != nil || old.Status != api.ReportSuperseded || !old.Stale || string(old.Payload) != string(final.Report.Payload) {
		t.Fatalf("old v1 report after v2 review = %+v err=%v", old.CritiqueReport, err)
	}
}
