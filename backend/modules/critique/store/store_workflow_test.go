package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/report"
	"bashart/backend/modules/critique/review"
	"bashart/backend/modules/critique/rubric"
)

type workflowSource struct {
	current string
	inputs  map[string][]api.ReviewInput
}

func (s *workflowSource) ReviewSnapshot(ctx context.Context, caller api.Caller, source api.SourceRef) (api.ReviewSnapshot, error) {
	if source.ObjectID != "asset-1" || source.Scope.ID != "asset-1" || caller.UserID != "u1" {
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

type workflowAuthorizer struct{ deny bool }

func (a *workflowAuthorizer) Authorize(ctx context.Context, caller api.Caller, action string, target api.AuthTarget) error {
	if a.deny || caller.UserID != "u1" {
		return api.ErrDenied
	}
	return nil
}

type workflowTask struct {
	id         string
	submission api.StepSubmission
	status     string
	result     []byte
}

type workflowTasks struct {
	seq   int
	byKey map[string]string
	byID  map[string]*workflowTask
}

func newWorkflowTasks() *workflowTasks {
	return &workflowTasks{byKey: map[string]string{}, byID: map[string]*workflowTask{}}
}

func (t *workflowTasks) SubmitStep(ctx context.Context, caller api.Caller, sub api.StepSubmission) (api.StepHandle, error) {
	t.seq++
	id := fmt.Sprintf("task-%d", t.seq)
	t.byID[id] = &workflowTask{id: id, submission: sub, status: api.TaskQueued}
	t.byKey[sub.IdempotencyKey] = id
	return api.StepHandle{TaskID: id, Status: api.TaskQueued}, nil
}

func (t *workflowTasks) StepState(ctx context.Context, caller api.Caller, taskID string) (api.StepState, error) {
	task, ok := t.byID[taskID]
	if !ok {
		return api.StepState{}, fmt.Errorf("task %q not found", taskID)
	}
	return api.StepState{TaskID: task.id, Status: task.status, Result: append([]byte(nil), task.result...)}, nil
}

func (t *workflowTasks) CancelStep(ctx context.Context, caller api.Caller, taskID string) (api.StepCancelResult, error) {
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

func workflowSceneJSON() string {
	return `{"scene":"portrait","confidence":0.9,"reason":"人物主体清晰，姿态是画面核心"}`
}

func workflowDimensionJSON(dimension string) string {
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

func driveWorkflowReview(t *testing.T, svc *review.T, tasks *workflowTasks, caller api.Caller, view api.ReviewView) api.ReviewView {
	t.Helper()
	for round := 0; round < 4; round++ {
		for _, step := range view.Steps {
			if step.Status != api.StepSubmitted {
				continue
			}
			task := tasks.byID[step.TaskID]
			if task == nil {
				t.Fatalf("submitted step has no task: %+v", step)
			}
			if step.Kind == api.StepKindScene {
				task.result = []byte(workflowSceneJSON())
			} else {
				task.result = []byte(workflowDimensionJSON(step.Dimension))
			}
			task.status = api.TaskSucceeded
		}
		next, err := svc.SyncReview(context.Background(), caller, view.Review.ID)
		if err != nil {
			t.Fatalf("sync workflow review: %v", err)
		}
		view = next
		if view.Review.Status == api.ReviewSucceeded {
			return view
		}
	}
	t.Fatalf("workflow review did not finish: %q", view.Review.Status)
	return view
}

// TestSQLite_ReviewWorkflowPersistsReportChain drives the real SQLite store
// and the review state machine together across a complete persisted pipeline:
// start -> scene step -> five specialized steps -> immutable report -> refresh
// with a fresh service instance -> stale detection -> rereview version 2.
func TestSQLite_ReviewWorkflowPersistsReportChain(t *testing.T) {
	ctx := context.Background()
	st := newSQLiteStore(t)
	if err := st.PutRubric(ctx, rubric.Default()); err != nil {
		t.Fatal(err)
	}
	source := &workflowSource{current: "3", inputs: map[string][]api.ReviewInput{
		"3": {{ID: "av-3", Kind: "image", Version: "3", Fingerprint: "content-3", ContentType: "image/png"}},
		"4": {{ID: "av-4", Kind: "image", Version: "4", Fingerprint: "content-4", ContentType: "image/png"}},
	}}
	auth := &workflowAuthorizer{}
	tasks := newWorkflowTasks()
	seq := 0
	svc, err := review.New(review.Deps{
		Store: st, Source: source, Authorizer: auth, Steps: tasks,
		Now:   func() time.Time { return fixedNow },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("wf-%d", seq), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	caller := api.Caller{UserID: "u1"}
	sourceRef := api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"},
		ObjectID: "asset-1", Kind: api.SourceKindImage}
	view, err := svc.StartReview(ctx, caller, api.StartReviewRequest{
		Source: sourceRef, Intent: api.ReviewIntent{Goal: "让主体更突出"},
		IdempotencyKey: "wf-req-1", MaxChargeMicrocredits: 500,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	view = driveWorkflowReview(t, svc, tasks, caller, view)
	if view.Report == nil || view.Review.Status != api.ReviewSucceeded {
		t.Fatalf("final view = %+v", view.Review)
	}
	if view.Report.ID != "critique-report-"+view.Review.ID || view.Report.Version != 1 {
		t.Fatalf("report identity = %q v%d", view.Report.ID, view.Report.Version)
	}
	payload, err := report.Unmarshal(view.Report.Payload)
	if err != nil {
		t.Fatalf("stored payload invalid: %v", err)
	}
	if len(payload.PriorityIssues) != 3 || len(payload.Suggestions) != 3 || payload.Summary.Verdict != api.ReportVerdictWeak {
		t.Fatalf("aggregate result = issues %d suggestions %d verdict %q", len(payload.PriorityIssues),
			len(payload.Suggestions), payload.Summary.Verdict)
	}
	// The persisted progress survives a fresh service instance: refresh/recovery.
	fresh, err := review.New(review.Deps{
		Store: st, Source: source, Authorizer: auth, Steps: tasks,
		Now:   func() time.Time { return fixedNow },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("wf-%d", seq), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := fresh.GetReview(ctx, caller, view.Review.ID)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshed.Review.ReportID != view.Report.ID || refreshed.StepsDone != 6 || refreshed.StepsTotal != 6 {
		t.Fatalf("refreshed view = %+v progress=%d/%d", refreshed.Review, refreshed.StepsDone, refreshed.StepsTotal)
	}
	steps, err := st.ListSteps(ctx, caller, view.Review.ID)
	if err != nil || len(steps) != 6 {
		t.Fatalf("persisted steps = %d err=%v", len(steps), err)
	}
	for _, step := range steps {
		if step.Status != api.StepSucceeded || step.TaskID == "" || step.ResultJSON == "" || step.BudgetMicrocredits != 500 {
			t.Fatalf("persisted step incomplete: %+v", step)
		}
	}
	got, err := fresh.GetReport(ctx, caller, view.Report.ID)
	if err != nil || got.Stale {
		t.Fatalf("fresh get report = stale %v err=%v", got.Stale, err)
	}
	// A new source version marks the stored report stale without deleting it.
	source.current = "4"
	stale, err := fresh.GetReport(ctx, caller, view.Report.ID)
	if err != nil || !stale.Stale {
		t.Fatalf("stale report = %+v err=%v", stale, err)
	}
	// Rereview appends report version 2; the old report stays readable and superseded.
	rereview, err := fresh.Rereview(ctx, caller, view.Report.ID, "wf-req-2")
	if err != nil {
		t.Fatalf("rereview: %v", err)
	}
	rereview = driveWorkflowReview(t, fresh, tasks, caller, rereview)
	if rereview.Report == nil || rereview.Report.Version != 2 || rereview.Review.Source.Version != "4" {
		t.Fatalf("rereview report = %+v", rereview.Report)
	}
	history, err := st.ListReports(ctx, caller, sourceRef)
	if err != nil || len(history) != 2 {
		t.Fatalf("report history = %d err=%v", len(history), err)
	}
	if history[0].Version != 2 || history[0].Status != api.ReportCurrent ||
		history[1].Version != 1 || history[1].Status != api.ReportSuperseded {
		t.Fatalf("history status = %d/%q %d/%q", history[0].Version, history[0].Status,
			history[1].Version, history[1].Status)
	}
	if string(history[1].Payload) != string(view.Report.Payload) {
		t.Fatal("old report payload changed after rereview")
	}
}
