// Package review owns the critique review state machine: it pins a source
// snapshot and rubric version, plans a scene judgement followed by the
// specialized dimension reviews, submits each step through the ordinary
// Task/Generation seam, reconciles task checkpoints, reuses succeeded steps on
// retry and attributes every late result only to its original pinned version.
package review

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/report"
	"bashart/backend/modules/critique/rubric"
)

// Deps is the complete dependency statement of the review state machine.
type Deps struct {
	Store      api.Store
	Source     api.CanvasReviewSource
	Authorizer api.Authorizer
	Steps      api.StepTasks
	Now        func() time.Time
	NewID      func() (string, error)
	// RubricVersion is the active rubric version; empty means
	// api.DefaultRubricVersion.
	RubricVersion string
}

// T is the review state machine.
type T struct {
	store        api.Store
	source       api.CanvasReviewSource
	auth         api.Authorizer
	tasks        api.StepTasks
	now          func() time.Time
	newID        func() (string, error)
	activeRubric string
}

// New validates the state-machine dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Source == nil || deps.Authorizer == nil || deps.Steps == nil {
		return nil, fmt.Errorf("%w: critique review Store, Source, Authorizer and Steps are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: critique review Now and NewID are required", api.ErrInvalid)
	}
	activeRubric := strings.TrimSpace(deps.RubricVersion)
	if activeRubric == "" {
		activeRubric = api.DefaultRubricVersion
	}
	return &T{store: deps.Store, source: deps.Source, auth: deps.Authorizer, tasks: deps.Steps,
		now: deps.Now, newID: deps.NewID, activeRubric: activeRubric}, nil
}

func (s *T) clock() time.Time { return s.now().UTC() }

// reportIDForJob is the deterministic identity of the immutable report that one
// review job produces. It makes report aggregation idempotent per job: a
// second AppendReportVersion with the same content returns the stored report
// instead of creating another version. A rereview creates a new job.
func reportIDForJob(jobID string) string { return "critique-report-" + jobID }

func validCaller(caller api.Caller) error {
	if strings.TrimSpace(caller.UserID) == "" {
		return fmt.Errorf("%w: authenticated caller is required", api.ErrInvalid)
	}
	return nil
}

func (s *T) authorize(ctx context.Context, caller api.Caller, action string, scope api.ScopeRef) error {
	if err := s.auth.Authorize(ctx, caller, action, api.AuthTarget{Scope: scope, OwnerUserID: caller.UserID}); err != nil {
		if errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrNotFound) {
			return fmt.Errorf("%w: %v", api.ErrDenied, err)
		}
		return fmt.Errorf("%w: %v", api.ErrDenied, err)
	}
	return nil
}

func sourceError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, api.ErrSourceMissing), errors.Is(err, api.ErrDenied), errors.Is(err, api.ErrInvalid):
		return err
	case errors.Is(err, api.ErrNotFound):
		return fmt.Errorf("%w: %v", api.ErrSourceMissing, err)
	default:
		return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
}

func (s *T) loadRubric(ctx context.Context, version string) (api.Rubric, error) {
	rv, err := s.store.GetRubric(ctx, version)
	if err != nil {
		return api.Rubric{}, err
	}
	return rubric.ParseVersion(rv)
}

// StartReview validates the request, authorizes the scope, takes the frozen
// snapshot, pins the job and dispatches its first pending step. Missing source,
// denied scope or an invalid snapshot return before any Task submission.
func (s *T) StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	if err := validateStartRequest(req); err != nil {
		return api.ReviewView{}, err
	}
	rubricVersion := strings.TrimSpace(req.RubricVersion)
	if rubricVersion == "" {
		rubricVersion = s.activeRubric
	}
	req.RubricVersion = rubricVersion
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	rb, err := s.loadRubric(ctx, rubricVersion)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.authorize(ctx, caller, api.ActionWrite, req.Source.Scope); err != nil {
		return api.ReviewView{}, err
	}
	hash, err := requestHash(req)
	if err != nil {
		return api.ReviewView{}, err
	}
	if req.IdempotencyKey != "" {
		existing, found, err := s.store.JobByRequestKey(ctx, caller.UserID, req.IdempotencyKey)
		if err != nil {
			return api.ReviewView{}, err
		}
		if found {
			if existing.RequestHash != hash {
				return api.ReviewView{}, fmt.Errorf("%w: idempotency key was already used with a different request", api.ErrConflict)
			}
			return s.view(ctx, caller, existing)
		}
	}
	snap, err := s.source.ReviewSnapshot(ctx, caller, req.Source)
	if err != nil {
		return api.ReviewView{}, sourceError(err)
	}
	if err := api.ValidateSnapshot(req.Source, snap); err != nil {
		return api.ReviewView{}, err
	}
	now := s.clock()
	id, err := s.newID()
	if err != nil {
		return api.ReviewView{}, fmt.Errorf("%w: new review id: %v", api.ErrUnavailable, err)
	}
	job := api.ReviewJob{
		ID: id, OwnerUserID: caller.UserID, Source: snap.Source, InputFingerprint: snap.InputFingerprint,
		RubricVersion: rubricVersion, Intent: req.Intent, MaxChargeMicrocredits: req.MaxChargeMicrocredits,
		Status: api.ReviewPending, Revision: 1, IdempotencyKey: req.IdempotencyKey, RequestHash: hash,
		CreatedAt: now, UpdatedAt: now,
	}
	saved, created, err := s.store.CreateJob(ctx, job)
	if err != nil {
		return api.ReviewView{}, err
	}
	if !created {
		if saved.RequestHash != hash {
			return api.ReviewView{}, fmt.Errorf("%w: idempotency key was already used with a different request", api.ErrConflict)
		}
		return s.view(ctx, caller, saved)
	}
	step, err := s.newStep(saved, rb, snap, 1, api.StepKindScene, "", nil, now)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.store.InsertSteps(ctx, []api.ReviewStep{step}); err != nil {
		return api.ReviewView{}, err
	}
	return s.SyncReview(ctx, caller, saved.ID)
}

func validateStartRequest(req api.StartReviewRequest) error {
	src := req.Source
	if src.Scope.Type != api.ScopeTypeAsset || strings.TrimSpace(src.Scope.ID) == "" ||
		strings.TrimSpace(src.ObjectID) == "" || src.Kind != api.SourceKindImage {
		return fmt.Errorf("%w: source must be an independent asset image (scope.type=%q, scope.id, object_id, kind=%q)",
			api.ErrInvalid, api.ScopeTypeAsset, api.SourceKindImage)
	}
	for _, value := range []string{src.Scope.ID, src.ObjectID, src.Version} {
		if utf8.RuneCountInString(value) > 256 {
			return fmt.Errorf("%w: source identifiers must be at most 256 characters", api.ErrInvalid)
		}
		if token := api.ForbiddenReference(value); token != "" {
			return fmt.Errorf("%w: source identifiers must not carry a URL or credential reference", api.ErrInvalid)
		}
	}
	if utf8.RuneCountInString(req.Intent.Goal) > 2000 || utf8.RuneCountInString(req.Intent.Instructions) > 4000 {
		return fmt.Errorf("%w: intent goal or instructions are too long", api.ErrInvalid)
	}
	for _, text := range []string{req.Intent.Goal, req.Intent.Instructions} {
		if token := api.ForbiddenReference(text); token != "" {
			return fmt.Errorf("%w: intent must not carry a URL or credential reference", api.ErrInvalid)
		}
	}
	if utf8.RuneCountInString(req.RubricVersion) > 128 || len(req.IdempotencyKey) > 200 {
		return fmt.Errorf("%w: rubric version or idempotency key is too long", api.ErrInvalid)
	}
	if req.MaxChargeMicrocredits < 0 {
		return fmt.Errorf("%w: max charge microcredits must not be negative", api.ErrInvalid)
	}
	return nil
}

func requestHash(req api.StartReviewRequest) (string, error) {
	copied := req
	copied.IdempotencyKey = ""
	body, err := json.Marshal(copied)
	if err != nil {
		return "", fmt.Errorf("%w: review request cannot be encoded", api.ErrInvalid)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func digest(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func stepReferences(inputs []api.ReviewInput) []api.StepReference {
	out := make([]api.StepReference, 0, len(inputs))
	for _, input := range inputs {
		out = append(out, api.StepReference{InputID: input.ID, Version: input.Version, Kind: input.Kind,
			Fingerprint: input.Fingerprint, ContentType: input.ContentType})
	}
	return out
}

func stepFingerprint(job api.ReviewJob, kind, dimension, prompt string, refs []api.StepReference) string {
	refsJSON, _ := json.Marshal(refs)
	return "sha256:" + digest(job.InputFingerprint, job.RubricVersion, job.Intent.Goal, job.Intent.Instructions,
		kind, dimension, prompt, string(refsJSON))
}

func stepIdempotencyKey(ownerUserID, jobID, kind, dimension string, attempt int, fingerprint, rubricVersion string) string {
	return "critique-step-" + digest(ownerUserID, jobID, kind, dimension, fmt.Sprintf("%d", attempt), fingerprint, rubricVersion)
}

func (s *T) newStep(job api.ReviewJob, rb api.Rubric, snap api.ReviewSnapshot, seq int, kind, dimension string,
	scene *api.SceneJudgement, now time.Time) (api.ReviewStep, error) {
	var prompt string
	if kind == api.StepKindScene {
		prompt = scenePrompt(rb, job.Intent)
	} else {
		dim, err := dimensionSpec(rb, dimension)
		if err != nil {
			return api.ReviewStep{}, err
		}
		if scene == nil {
			return api.ReviewStep{}, fmt.Errorf("%w: a scene judgement is required before a dimension step", api.ErrInvalid)
		}
		prompt = dimensionPrompt(rb, job.Intent, *scene, dim)
	}
	refs := stepReferences(snap.Inputs)
	fp := stepFingerprint(job, kind, dimension, prompt, refs)
	input := api.StepInput{Kind: kind, Dimension: dimension, Prompt: prompt, RubricVersion: job.RubricVersion, References: refs}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return api.ReviewStep{}, fmt.Errorf("%w: step input cannot be encoded", api.ErrInvalid)
	}
	id, err := s.newID()
	if err != nil {
		return api.ReviewStep{}, fmt.Errorf("%w: new step id: %v", api.ErrUnavailable, err)
	}
	return api.ReviewStep{
		ID: id, JobID: job.ID, OwnerUserID: job.OwnerUserID, Seq: seq, Kind: kind, Dimension: dimension,
		Status: api.StepPending, IdempotencyKey: stepIdempotencyKey(job.OwnerUserID, job.ID, kind, dimension, 1, fp, job.RubricVersion),
		InputFingerprint: fp, InputJSON: string(inputJSON), CreatedAt: now, UpdatedAt: now, Revision: 1,
	}, nil
}

func dimensionSpec(rb api.Rubric, dimension string) (api.DimensionSpec, error) {
	for _, dim := range rb.Dimensions {
		if dim.ID == dimension {
			return dim, nil
		}
	}
	return api.DimensionSpec{}, fmt.Errorf("%w: unknown dimension %q", api.ErrInvalid, dimension)
}

func scenePrompt(rb api.Rubric, intent api.ReviewIntent) string {
	var b strings.Builder
	b.WriteString("你是 bashArt 的 AI 图片批改引擎。请只依据附带图片和下列规则工作，不编造不可见证据。\n")
	b.WriteString("任务：场景判断。从可选场景中选择一个场景，给出 0 到 1 的置信度与理由。\n")
	b.WriteString("输出仅限一个 JSON 对象，字段只能是 scene、confidence、reason：\n")
	b.WriteString("{\"scene\":\"<场景id>\",\"confidence\":0.0,\"reason\":\"...\"}\n")
	b.WriteString("不得输出 JSON 之外的文字，不得输出 URL、图片数据或凭据。\n")
	b.WriteString("[规则版本] " + rb.Version + "\n")
	b.WriteString("[创作意图]\n目标：" + intent.Goal + "\n补充：" + intent.Instructions + "\n")
	b.WriteString("[可选场景]\n")
	for _, scene := range rb.Scenes {
		b.WriteString("- " + scene.ID + "：" + scene.Title + "；" + scene.Description + "\n")
	}
	b.WriteString("[图片输入] 仅通过 references 附带的已授权图片版本提供。\n")
	return b.String()
}

func dimensionPrompt(rb api.Rubric, intent api.ReviewIntent, scene api.SceneJudgement, dim api.DimensionSpec) string {
	var b strings.Builder
	b.WriteString("你是 bashArt 的 AI 图片批改引擎。请只依据附带图片和下列规则工作，不编造不可见证据。\n")
	b.WriteString("任务：专项评审。维度：" + dim.ID + "（" + dim.Title + "）。\n")
	b.WriteString("输出仅限一个 JSON 对象，字段只能是 dimension、verdict、summary、strengths、issues：\n")
	b.WriteString("{\"dimension\":\"" + dim.ID + "\",\"verdict\":\"pass|concern|fail\",\"summary\":\"...\",")
	b.WriteString("\"strengths\":[{\"dimension\":\"" + dim.ID + "\",\"title\":\"...\",\"reason\":\"...\"}],")
	b.WriteString("\"issues\":[{\"id\":\"...\",\"dimension\":\"" + dim.ID + "\",\"severity\":\"critical|major|minor\",")
	b.WriteString("\"title\":\"...\",\"reason\":\"...\",\"evidence\":\"strong|moderate|insufficient\",")
	b.WriteString("\"location\":{\"scope\":\"box\",\"box\":{\"x\":0.0,\"y\":0.0,\"width\":0.1,\"height\":0.1}},")
	b.WriteString("\"next_step\":\"...\",\"recheck\":\"...\"}]}\n")
	b.WriteString("规则：verdict=pass 时不得带 issues；concern 或 fail 至少一项 issue。")
	b.WriteString("location.scope 只能是 box 或 global；box 的 x、y、width、height 均在 0 到 1，width/height>0，x+width<=1，y+height<=1。")
	b.WriteString("证据不足（evidence=insufficient）时 location 使用 {\"scope\":\"global\"}。")
	b.WriteString("不得输出 URL、图片数据或凭据。\n")
	b.WriteString("[规则版本] " + rb.Version + "\n")
	b.WriteString("[场景判断] " + scene.Scene + "（置信度 " + fmt.Sprintf("%.2f", scene.Confidence) + "）：" + scene.Reason + "\n")
	b.WriteString("[维度规则] " + dim.Title + "：" + dim.Guidance + "\n")
	if len(dim.Checks) > 0 {
		b.WriteString("[检查项]\n")
		for _, check := range dim.Checks {
			b.WriteString("- " + check + "\n")
		}
	}
	b.WriteString("[创作意图]\n目标：" + intent.Goal + "\n补充：" + intent.Instructions + "\n")
	b.WriteString("[图片输入] 仅通过 references 附带的已授权图片版本提供。\n")
	return b.String()
}

// GetReview returns the persisted progress projection without touching the
// source or any task.
func (s *T) GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	job, err := s.store.GetJob(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.authorize(ctx, caller, api.ActionRead, job.Source.Scope); err != nil {
		return api.ReviewView{}, err
	}
	return s.view(ctx, caller, job)
}

// SyncReview reconciles submitted steps with their ordinary task states,
// detects source/input/rubric staleness, plans the specialized reviews after
// the scene judgement, aggregates the final report and dispatches the steps
// that are ready now. It is the resumable "refresh" of the review.
func (s *T) SyncReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		view, err := s.syncOnce(ctx, caller, jobID)
		if err == nil {
			return view, nil
		}
		if !errors.Is(err, api.ErrConflict) {
			return api.ReviewView{}, err
		}
		lastErr = err
	}
	return api.ReviewView{}, lastErr
}

func terminalJob(status string) bool {
	return status == api.ReviewSucceeded || status == api.ReviewFailed || status == api.ReviewCanceled
}

func allStepsSucceeded(steps []api.ReviewStep) bool {
	for _, step := range steps {
		if step.Status != api.StepSucceeded {
			return false
		}
	}
	return len(steps) > 0
}

func (s *T) syncOnce(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	job, err := s.store.GetJob(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.authorize(ctx, caller, api.ActionRead, job.Source.Scope); err != nil {
		return api.ReviewView{}, err
	}
	rb, err := s.loadRubric(ctx, job.RubricVersion)
	if err != nil {
		return api.ReviewView{}, err
	}
	steps, err := s.store.ListSteps(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	// 1. Reconcile every submitted step with its ordinary task snapshot.
	for i := range steps {
		step := steps[i]
		if step.Status != api.StepSubmitted {
			continue
		}
		if err := s.reconcileStep(ctx, caller, &job, &step, rb); err != nil {
			return api.ReviewView{}, err
		}
	}
	job, steps, err = s.reload(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	if job.Status == api.ReviewSucceeded || job.Status == api.ReviewFailed || job.Status == api.ReviewCanceled {
		return s.view(ctx, caller, job)
	}
	now := s.clock()
	// 2. Detect a source / input / rubric change and stop dispatching further
	// paid steps. Results already produced stay attributed to the pinned version.
	// A source that can no longer be read (missing image or revoked access) is
	// fail-closed: SyncReview returns before any dispatch, so no model request
	// is issued from a stale prompt.
	stale := job.Status == api.ReviewStale
	if !stale {
		currentRequest := api.SourceRef{Scope: job.Source.Scope, ObjectID: job.Source.ObjectID, Kind: job.Source.Kind}
		current, serr := s.source.ReviewSnapshot(ctx, caller, currentRequest)
		if serr != nil {
			return api.ReviewView{}, sourceError(serr)
		}
		if verr := api.ValidateSnapshot(currentRequest, current); verr != nil {
			return api.ReviewView{}, verr
		}
		stale = current.Source.Version != job.Source.Version ||
			current.InputFingerprint != job.InputFingerprint ||
			job.RubricVersion != s.activeRubric
		if stale {
			job.Status = api.ReviewStale
			job.ErrorCode = api.ErrorCodeStale
			job.UpdatedAt = now
			job.FinishedAt = now
			job, err = s.store.UpdateJob(ctx, job, job.Revision)
			if err != nil {
				return api.ReviewView{}, err
			}
			steps, err = s.store.ListSteps(ctx, caller, jobID)
			if err != nil {
				return api.ReviewView{}, err
			}
		}
	}
	// 3. A succeeded scene judgement plans the specialized dimension steps.
	sceneStep, hasScene := findStep(steps, api.StepKindScene, "")
	if !stale && hasScene && sceneStep.Status == api.StepSucceeded && !hasDimensionSteps(steps) {
		var scene api.SceneJudgement
		if err := json.Unmarshal([]byte(sceneStep.ResultJSON), &scene); err != nil {
			return api.ReviewView{}, fmt.Errorf("%w: stored scene checkpoint is not valid json", api.ErrInvalid)
		}
		dims, derr := rubric.ForScene(rb, scene.Scene)
		if derr != nil {
			return api.ReviewView{}, fmt.Errorf("%w: %v", api.ErrInvalidOutput, derr)
		}
		snap, serr := s.snapshotForJob(ctx, caller, job)
		if serr != nil {
			return api.ReviewView{}, serr
		}
		planned := make([]api.ReviewStep, 0, len(dims))
		for i, dim := range dims {
			step, nerr := s.newStep(job, rb, snap, 2+i, api.StepKindDimension, dim.ID, &scene, now)
			if nerr != nil {
				return api.ReviewView{}, nerr
			}
			planned = append(planned, step)
		}
		if err := s.store.InsertSteps(ctx, planned); err != nil {
			return api.ReviewView{}, err
		}
		steps, err = s.store.ListSteps(ctx, caller, jobID)
		if err != nil {
			return api.ReviewView{}, err
		}
	}
	// 4. Every planned step succeeded: aggregate and append a new immutable
	// report version. This also serves a stale job whose late results all landed.
	sceneStep, hasScene = findStep(steps, api.StepKindScene, "")
	if hasScene && sceneStep.Status == api.StepSucceeded && hasDimensionSteps(steps) &&
		allStepsSucceeded(steps) && job.ReportID == "" {
		payload, aerr := s.aggregate(rb, job, sceneStep, steps)
		if aerr != nil {
			return api.ReviewView{}, aerr
		}
		raw, merr := report.Marshal(payload)
		if merr != nil {
			return api.ReviewView{}, fmt.Errorf("%w: encode report payload", api.ErrInvalid)
		}
		// One review job owns exactly one report identity. A retried or
		// concurrent aggregation of the same job therefore replays the same
		// immutable report instead of appending a spurious second version.
		// Rereview starts a new job and gets a new report id/version.
		appended, aerr := s.store.AppendReportVersion(ctx, api.CritiqueReport{
			ID: reportIDForJob(job.ID), OwnerUserID: caller.UserID, Source: job.Source,
			InputFingerprint: job.InputFingerprint, RubricVersion: job.RubricVersion,
			Payload: raw, CreatedAt: now,
		})
		if aerr != nil {
			return api.ReviewView{}, aerr
		}
		job.ReportID = appended.ID
		job.UpdatedAt = now
		job.FinishedAt = now
		if job.Status != api.ReviewStale {
			job.Status = api.ReviewSucceeded
			job.ErrorCode = ""
		} else {
			job.ErrorCode = api.ErrorCodeStale
		}
		job, err = s.store.UpdateJob(ctx, job, job.Revision)
		if err != nil {
			return api.ReviewView{}, err
		}
		return s.view(ctx, caller, job)
	}
	if stale || terminalJob(job.Status) {
		return s.view(ctx, caller, job)
	}
	// 5. Dispatch the pending steps whose prerequisites are already satisfied.
	ready := make(map[string]bool)
	for i := range steps {
		step := steps[i]
		if step.Status != api.StepPending {
			continue
		}
		if step.Kind == api.StepKindDimension && (!hasScene || sceneStep.Status != api.StepSucceeded) {
			continue
		}
		if step.Kind == api.StepKindScene && (!hasScene || sceneStep.Status != api.StepPending) {
			continue
		}
		ready[step.ID] = true
	}
	submittedAny := false
	for i := range steps {
		step := steps[i]
		if !ready[step.ID] {
			continue
		}
		if err := s.authorize(ctx, caller, api.ActionWrite, job.Source.Scope); err != nil {
			return api.ReviewView{}, err
		}
		var input api.StepInput
		if err := json.Unmarshal([]byte(step.InputJSON), &input); err != nil {
			return api.ReviewView{}, fmt.Errorf("%w: stored step input is not valid json", api.ErrInvalid)
		}
		nextAttempt := step.Attempt + 1
		key := stepIdempotencyKey(step.OwnerUserID, step.JobID, step.Kind, step.Dimension, nextAttempt,
			step.InputFingerprint, job.RubricVersion)
		submission := api.StepSubmission{
			JobID: job.ID, StepID: step.ID, OwnerUserID: caller.UserID, Kind: step.Kind, Dimension: step.Dimension,
			IdempotencyKey: key, Fingerprint: step.InputFingerprint, RubricVersion: job.RubricVersion,
			Prompt: input.Prompt, References: input.References, MaxChargeMicrocredits: job.MaxChargeMicrocredits,
		}
		handle, herr := s.tasks.SubmitStep(ctx, caller, submission)
		if herr != nil {
			return api.ReviewView{}, fmt.Errorf("%w: submit review step: %v", api.ErrUnavailable, herr)
		}
		if strings.TrimSpace(handle.TaskID) == "" {
			return api.ReviewView{}, fmt.Errorf("%w: task submission returned an empty task id", api.ErrUnavailable)
		}
		step.Status = api.StepSubmitted
		step.TaskID = handle.TaskID
		step.Attempt = nextAttempt
		step.IdempotencyKey = key
		step.BudgetMicrocredits = job.MaxChargeMicrocredits
		step.ErrorCode = ""
		step.UpdatedAt = now
		if _, uerr := s.store.UpdateStep(ctx, step, step.Revision); uerr != nil {
			return api.ReviewView{}, uerr
		}
		submittedAny = true
	}
	if submittedAny && job.Status == api.ReviewPending {
		job.Status = api.ReviewRunning
		job.UpdatedAt = now
		job, err = s.store.UpdateJob(ctx, job, job.Revision)
		if err != nil {
			return api.ReviewView{}, err
		}
	}
	return s.view(ctx, caller, job)
}

func (s *T) reload(ctx context.Context, caller api.Caller, jobID string) (api.ReviewJob, []api.ReviewStep, error) {
	job, err := s.store.GetJob(ctx, caller, jobID)
	if err != nil {
		return api.ReviewJob{}, nil, err
	}
	steps, err := s.store.ListSteps(ctx, caller, jobID)
	if err != nil {
		return api.ReviewJob{}, nil, err
	}
	return job, steps, nil
}

func (s *T) snapshotForJob(ctx context.Context, caller api.Caller, job api.ReviewJob) (api.ReviewSnapshot, error) {
	snap, err := s.source.ReviewSnapshot(ctx, caller, job.Source)
	if err != nil {
		return api.ReviewSnapshot{}, sourceError(err)
	}
	if err := api.ValidateSnapshot(job.Source, snap); err != nil {
		return api.ReviewSnapshot{}, err
	}
	if snap.InputFingerprint != job.InputFingerprint {
		return api.ReviewSnapshot{}, fmt.Errorf("%w: review input changed while planning", api.ErrStale)
	}
	return snap, nil
}

func findStep(steps []api.ReviewStep, kind, dimension string) (api.ReviewStep, bool) {
	for _, step := range steps {
		if step.Kind == kind && step.Dimension == dimension {
			return step, true
		}
	}
	return api.ReviewStep{}, false
}

func hasDimensionSteps(steps []api.ReviewStep) bool {
	for _, step := range steps {
		if step.Kind == api.StepKindDimension {
			return true
		}
	}
	return false
}

// reconcileStep applies one ordinary task snapshot to a submitted step.
func (s *T) reconcileStep(ctx context.Context, caller api.Caller, job *api.ReviewJob, step *api.ReviewStep, rb api.Rubric) error {
	if strings.TrimSpace(step.TaskID) == "" {
		return fmt.Errorf("%w: submitted review step has no task id", api.ErrUnavailable)
	}
	state, err := s.tasks.StepState(ctx, caller, step.TaskID)
	if err != nil {
		return fmt.Errorf("%w: review step task state: %v", api.ErrUnavailable, err)
	}
	now := s.clock()
	switch state.Status {
	case api.TaskQueued, api.TaskRunning:
		return nil
	case api.TaskSucceeded:
		normalized, verr := validateStepOutput(step.Kind, step.Dimension, rb, state.Result)
		if verr != nil {
			step.Status = api.StepFailed
			step.ErrorCode = api.ErrorCodeInvalidOutput
			step.UpdatedAt = now
			step.FinishedAt = now
			if _, uerr := s.store.UpdateStep(ctx, *step, step.Revision); uerr != nil {
				return uerr
			}
			if !terminalJob(job.Status) && job.Status != api.ReviewStale {
				job.Status = api.ReviewFailed
				job.ErrorCode = api.ErrorCodeInvalidOutput
				job.UpdatedAt = now
				job.FinishedAt = now
				if _, uerr := s.store.UpdateJob(ctx, *job, job.Revision); uerr != nil {
					return uerr
				}
			}
			return verr
		}
		step.Status = api.StepSucceeded
		step.ResultJSON = normalized
		step.ErrorCode = ""
		step.UpdatedAt = now
		step.FinishedAt = now
		_, uerr := s.store.UpdateStep(ctx, *step, step.Revision)
		return uerr
	case api.TaskFailed:
		step.Status = api.StepFailed
		step.ErrorCode = api.ErrorCodeStepFailed
		step.UpdatedAt = now
		step.FinishedAt = now
		if _, uerr := s.store.UpdateStep(ctx, *step, step.Revision); uerr != nil {
			return uerr
		}
		if !jobTerminalOrStale(job.Status) {
			job.Status = api.ReviewFailed
			job.ErrorCode = api.ErrorCodeStepFailed
			job.UpdatedAt = now
			job.FinishedAt = now
			if _, uerr := s.store.UpdateJob(ctx, *job, job.Revision); uerr != nil {
				return uerr
			}
		}
		return nil
	case api.TaskCanceled:
		step.Status = api.StepCanceled
		step.ErrorCode = api.ErrorCodeTaskCanceled
		step.UpdatedAt = now
		step.FinishedAt = now
		if _, uerr := s.store.UpdateStep(ctx, *step, step.Revision); uerr != nil {
			return uerr
		}
		if job.Status != api.ReviewCanceled && !jobTerminalOrStale(job.Status) {
			job.Status = api.ReviewFailed
			job.ErrorCode = api.ErrorCodeTaskCanceled
			job.UpdatedAt = now
			job.FinishedAt = now
			if _, uerr := s.store.UpdateJob(ctx, *job, job.Revision); uerr != nil {
				return uerr
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: task %s reported unknown state %q", api.ErrUnavailable, step.TaskID, state.Status)
	}
}

func jobTerminalOrStale(status string) bool {
	return terminalJob(status) || status == api.ReviewStale
}

func validateStepOutput(kind, dimension string, rb api.Rubric, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("%w: task succeeded without a result", api.ErrInvalidOutput)
	}
	switch kind {
	case api.StepKindScene:
		scene, err := report.DecodeScene(raw, rb)
		if err != nil {
			return "", err
		}
		body, err := json.Marshal(scene)
		if err != nil {
			return "", fmt.Errorf("%w: encode scene checkpoint", api.ErrInvalidOutput)
		}
		return string(body), nil
	case api.StepKindDimension:
		review, err := report.DecodeDimension(raw, rb, dimension)
		if err != nil {
			return "", err
		}
		body, err := json.Marshal(review)
		if err != nil {
			return "", fmt.Errorf("%w: encode dimension checkpoint", api.ErrInvalidOutput)
		}
		return string(body), nil
	default:
		return "", fmt.Errorf("%w: unknown step kind %q", api.ErrInvalid, kind)
	}
}

func (s *T) aggregate(rb api.Rubric, job api.ReviewJob, sceneStep api.ReviewStep, steps []api.ReviewStep) (api.ReportPayload, error) {
	scene, err := report.DecodeScene([]byte(sceneStep.ResultJSON), rb)
	if err != nil {
		return api.ReportPayload{}, err
	}
	reviews := make([]api.DimensionReview, 0, len(steps))
	for _, step := range steps {
		if step.Kind != api.StepKindDimension {
			continue
		}
		review, derr := report.DecodeDimension([]byte(step.ResultJSON), rb, step.Dimension)
		if derr != nil {
			return api.ReportPayload{}, derr
		}
		reviews = append(reviews, review)
	}
	return report.Aggregate(rb, job.Intent, scene, reviews)
}

// CancelReview stops future dispatch and asks the ordinary task seam to cancel
// the already submitted steps. A cancel that races with a completed job never
// overwrites the winner; it returns the current persisted view.
func (s *T) CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	job, err := s.store.GetJob(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.authorize(ctx, caller, api.ActionWrite, job.Source.Scope); err != nil {
		return api.ReviewView{}, err
	}
	now := s.clock()
	if job.Status == api.ReviewPending || job.Status == api.ReviewRunning {
		job.Status = api.ReviewCanceled
		job.ErrorCode = ""
		job.UpdatedAt = now
		job.FinishedAt = now
		updated, uerr := s.store.UpdateJob(ctx, job, job.Revision)
		if uerr != nil {
			if errors.Is(uerr, api.ErrConflict) {
				latest, lerr := s.store.GetJob(ctx, caller, jobID)
				if lerr != nil {
					return api.ReviewView{}, lerr
				}
				return s.view(ctx, caller, latest)
			}
			return api.ReviewView{}, uerr
		}
		job = updated
	}
	steps, err := s.store.ListSteps(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	for i := range steps {
		step := steps[i]
		switch step.Status {
		case api.StepPending:
			step.Status = api.StepCanceled
			step.ErrorCode = ""
			step.UpdatedAt = now
			step.FinishedAt = now
			if _, uerr := s.store.UpdateStep(ctx, step, step.Revision); uerr != nil && !errors.Is(uerr, api.ErrConflict) {
				return api.ReviewView{}, uerr
			}
		case api.StepSubmitted:
			if strings.TrimSpace(step.TaskID) == "" {
				continue
			}
			result, cerr := s.tasks.CancelStep(ctx, caller, step.TaskID)
			if cerr != nil {
				// The task side is not reachable now. The step stays submitted
				// and is reconciled by a later SyncReview; cancellation of the
				// business job already stops every future dispatch.
				continue
			}
			if result.Canceled || result.Status == api.TaskCanceled {
				step.Status = api.StepCanceled
				step.UpdatedAt = now
				step.FinishedAt = now
				if _, uerr := s.store.UpdateStep(ctx, step, step.Revision); uerr != nil && !errors.Is(uerr, api.ErrConflict) {
					return api.ReviewView{}, uerr
				}
				continue
			}
			// Task already reached a terminal state (or cannot be canceled):
			// record its checkpoint on this original job only; the job stays
			// canceled and never aggregates a new report.
			state, serr := s.tasks.StepState(ctx, caller, step.TaskID)
			if serr != nil {
				continue
			}
			switch state.Status {
			case api.TaskSucceeded:
				step.Status = api.StepSucceeded
				step.ResultJSON = string(state.Result)
				step.ErrorCode = ""
				step.UpdatedAt = now
				step.FinishedAt = now
			case api.TaskFailed:
				step.Status = api.StepFailed
				step.ErrorCode = api.ErrorCodeStepFailed
				step.UpdatedAt = now
				step.FinishedAt = now
			case api.TaskCanceled:
				step.Status = api.StepCanceled
				step.ErrorCode = api.ErrorCodeTaskCanceled
				step.UpdatedAt = now
				step.FinishedAt = now
			default:
				continue
			}
			if _, uerr := s.store.UpdateStep(ctx, step, step.Revision); uerr != nil && !errors.Is(uerr, api.ErrConflict) {
				return api.ReviewView{}, uerr
			}
		}
	}
	return s.view(ctx, caller, job)
}

// RetryReview retries a failed review without losing any succeeded step: only
// failed/canceled steps return to pending and get a fresh attempt idempotency
// key. If the source version, input fingerprint or active rubric changed, the
// retry is refused with ErrStale and a new review is the only path.
func (s *T) RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	job, err := s.store.GetJob(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	if err := s.authorize(ctx, caller, api.ActionWrite, job.Source.Scope); err != nil {
		return api.ReviewView{}, err
	}
	if job.Status != api.ReviewFailed {
		return api.ReviewView{}, fmt.Errorf("%w: only a failed review can be retried", api.ErrConflict)
	}
	// Re-read the current snapshot of the object. A retry is only valid while
	// the source version, input fingerprint and active rubric are unchanged;
	// otherwise the user must start a new review (ErrStale).
	snap, err := s.source.ReviewSnapshot(ctx, caller, api.SourceRef{
		Scope: job.Source.Scope, ObjectID: job.Source.ObjectID, Kind: job.Source.Kind})
	if err != nil {
		return api.ReviewView{}, sourceError(err)
	}
	if err := api.ValidateSnapshot(api.SourceRef{Scope: job.Source.Scope, ObjectID: job.Source.ObjectID, Kind: job.Source.Kind}, snap); err != nil {
		return api.ReviewView{}, err
	}
	if snap.Source.Version != job.Source.Version || snap.InputFingerprint != job.InputFingerprint ||
		job.RubricVersion != s.activeRubric {
		return api.ReviewView{}, fmt.Errorf("%w: source, input or rubric changed; start a new review", api.ErrStale)
	}
	steps, err := s.store.ListSteps(ctx, caller, jobID)
	if err != nil {
		return api.ReviewView{}, err
	}
	now := s.clock()
	for i := range steps {
		step := steps[i]
		if step.Status != api.StepFailed && step.Status != api.StepCanceled {
			continue
		}
		step.Status = api.StepPending
		step.ErrorCode = ""
		step.TaskID = ""
		step.FinishedAt = time.Time{}
		step.UpdatedAt = now
		if _, uerr := s.store.UpdateStep(ctx, step, step.Revision); uerr != nil {
			return api.ReviewView{}, uerr
		}
	}
	job.Status = api.ReviewRunning
	job.ErrorCode = ""
	job.FinishedAt = time.Time{}
	job.UpdatedAt = now
	updated, err := s.store.UpdateJob(ctx, job, job.Revision)
	if err != nil {
		return api.ReviewView{}, err
	}
	return s.SyncReview(ctx, caller, updated.ID)
}

// Rereview starts a new review for the report's source at its current version
// with the current rubric version. The previous report stays readable and is
// superseded only when the new report version is appended.
func (s *T) Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReviewView{}, err
	}
	previous, err := s.store.GetReport(ctx, caller, reportID)
	if err != nil {
		return api.ReviewView{}, err
	}
	intent := api.ReviewIntent{}
	var maxCharge int64
	if job, found, jerr := s.store.JobByReportID(ctx, caller, reportID); jerr != nil {
		return api.ReviewView{}, jerr
	} else if found {
		intent = job.Intent
		maxCharge = job.MaxChargeMicrocredits
	}
	return s.StartReview(ctx, caller, api.StartReviewRequest{
		Source: api.SourceRef{Scope: previous.Source.Scope, ObjectID: previous.Source.ObjectID, Kind: previous.Source.Kind},
		Intent: intent, RubricVersion: s.activeRubric, IdempotencyKey: idempotencyKey,
		MaxChargeMicrocredits: maxCharge,
	})
}

// ListReviews returns the caller's review jobs for a source lineage.
func (s *T) ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	if err := validCaller(caller); err != nil {
		return nil, err
	}
	if err := s.authorize(ctx, caller, api.ActionRead, source.Scope); err != nil {
		return nil, err
	}
	return s.store.ListJobs(ctx, caller, source)
}

// GetReport returns one owner-scoped report with its staleness against the
// current source snapshot and the active rubric version.
func (s *T) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error) {
	if err := validCaller(caller); err != nil {
		return api.ReportView{}, err
	}
	report, err := s.store.GetReport(ctx, caller, reportID)
	if err != nil {
		return api.ReportView{}, err
	}
	// Reading a report still requires the caller's read permission on the
	// source scope. Owner-scoped storage only says who stored the report; it
	// does not replace the capability authorizer. A denied read fails closed.
	if err := s.authorize(ctx, caller, api.ActionRead, report.Source.Scope); err != nil {
		return api.ReportView{}, err
	}
	views, err := s.reportViews(ctx, caller, []api.CritiqueReport{report})
	if err != nil {
		return api.ReportView{}, err
	}
	return views[0], nil
}

// ListReports returns the owner-scoped report history of one source lineage
// with per-version staleness.
func (s *T) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error) {
	if err := validCaller(caller); err != nil {
		return nil, err
	}
	if err := s.authorize(ctx, caller, api.ActionRead, source.Scope); err != nil {
		return nil, err
	}
	reports, err := s.store.ListReports(ctx, caller, source)
	if err != nil {
		return nil, err
	}
	return s.reportViews(ctx, caller, reports)
}

func (s *T) reportViews(ctx context.Context, caller api.Caller, reports []api.CritiqueReport) ([]api.ReportView, error) {
	out := make([]api.ReportView, len(reports))
	if len(reports) == 0 {
		return out, nil
	}
	first := reports[0]
	currentRequest := api.SourceRef{Scope: first.Source.Scope, ObjectID: first.Source.ObjectID, Kind: first.Source.Kind}
	current, snapErr := s.source.ReviewSnapshot(ctx, caller, currentRequest)
	if snapErr == nil {
		snapErr = api.ValidateSnapshot(currentRequest, current)
	}
	for i, report := range reports {
		view := api.ReportView{CritiqueReport: report}
		if snapErr != nil {
			view.Stale = true
			view.StaleReasons = []string{"source_unavailable"}
		} else {
			view.StaleReasons = api.StaleReasons(report, current, s.activeRubric)
			view.Stale = len(view.StaleReasons) > 0 || api.Stale(report, current, s.activeRubric)
			if view.Stale && len(view.StaleReasons) == 0 {
				view.StaleReasons = []string{"stale"}
			}
		}
		out[i] = view
	}
	return out, nil
}

func (s *T) view(ctx context.Context, caller api.Caller, job api.ReviewJob) (api.ReviewView, error) {
	steps, err := s.store.ListSteps(ctx, caller, job.ID)
	if err != nil {
		return api.ReviewView{}, err
	}
	view := api.ReviewView{Review: job, Steps: steps, StepsTotal: len(steps)}
	for _, step := range steps {
		if step.Status == api.StepSucceeded {
			view.StepsDone++
		}
	}
	if job.ReportID != "" {
		report, rerr := s.store.GetReport(ctx, caller, job.ReportID)
		if rerr != nil {
			if !errors.Is(rerr, api.ErrNotFound) {
				return api.ReviewView{}, rerr
			}
		} else {
			views, verr := s.reportViews(ctx, caller, []api.CritiqueReport{report})
			if verr != nil {
				return api.ReviewView{}, verr
			}
			view.Report = &views[0]
		}
	}
	return view, nil
}
