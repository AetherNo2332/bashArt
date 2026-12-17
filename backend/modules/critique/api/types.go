package api

import "time"

// Scope and source vocabulary for the independent asset entry. Canvas scopes
// are deliberately absent: the canvas integration is a later, separately
// accepted slice and the domain model never depends on canvas types.
const (
	ScopeTypeAsset  = "asset"
	SourceKindImage = "image"
)

// Report and rubric schema identifiers.
const (
	ReportSchemaV1       = "critique-report/v1"
	RubricFormatV1       = "critique-rubric/v1"
	DefaultRubricVersion = "critique-rubric/v1"
)

// Review lifecycle states. A review is pinned to the source snapshot taken at
// start; a late result is only ever attributed to that original pin.
const (
	ReviewPending   = "pending"
	ReviewRunning   = "running"
	ReviewSucceeded = "succeeded"
	ReviewFailed    = "failed"
	ReviewCanceled  = "canceled"
	ReviewStale     = "stale"
)

// Step lifecycle states. Steps are the ordinary Task/Generation units of a
// review: one scene judgement followed by one specialized review per selected
// dimension.
const (
	StepPending   = "pending"
	StepSubmitted = "submitted"
	StepSucceeded = "succeeded"
	StepFailed    = "failed"
	StepCanceled  = "canceled"
)

const (
	StepKindScene     = "scene"
	StepKindDimension = "dimension"
)

// Step task states are the normalized vocabulary of the StepTasks port. The
// assembly adapter maps capability/task execution states onto these values.
const (
	TaskQueued    = "queued"
	TaskRunning   = "running"
	TaskSucceeded = "succeeded"
	TaskFailed    = "failed"
	TaskCanceled  = "canceled"
)

// Stored error codes for failed or invalidated jobs and steps.
const (
	ErrorCodeStepFailed      = "step_failed"
	ErrorCodeTaskCanceled    = "task_canceled"
	ErrorCodeInvalidOutput   = "invalid_output"
	ErrorCodeStale           = "source_stale"
	ErrorCodeTaskUnavailable = "task_unavailable"
)

// Review verdict, severity, evidence and location vocabulary.
const (
	VerdictPass    = "pass"
	VerdictConcern = "concern"
	VerdictFail    = "fail"

	SeverityCritical = "critical"
	SeverityMajor    = "major"
	SeverityMinor    = "minor"

	EvidenceStrong       = "strong"
	EvidenceModerate     = "moderate"
	EvidenceInsufficient = "insufficient"

	LocationBox    = "box"
	LocationGlobal = "global"

	ReportVerdictStrong = "strong"
	ReportVerdictFair   = "fair"
	ReportVerdictWeak   = "weak"
)

// Rubric is the immutable rule payload of one rubric version. Scenes select
// which dimensions are reviewed; each dimension carries its own guidance.
type Rubric struct {
	Format     string          `json:"format"`
	Version    string          `json:"version"`
	Scenes     []SceneSpec     `json:"scenes"`
	Dimensions []DimensionSpec `json:"dimensions"`
}

// SceneSpec maps one judged scene to its specialized review dimensions.
type SceneSpec struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Dimensions  []string `json:"dimensions"`
}

// DimensionSpec is one specialized review dimension.
type DimensionSpec struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Guidance string   `json:"guidance,omitempty"`
	Checks   []string `json:"checks,omitempty"`
}

// ReviewIntent is the creator's editing intent for one review.
type ReviewIntent struct {
	Goal         string `json:"goal,omitempty"`
	Instructions string `json:"instructions,omitempty"`
}

// StartReviewRequest starts one review for an independent asset image version.
// An empty Source.Version asks the source adapter for the current version.
// IdempotencyKey is optional; when set, a replay with the same request returns
// the same review and a different request is refused.
type StartReviewRequest struct {
	Source                SourceRef    `json:"source"`
	Intent                ReviewIntent `json:"intent"`
	RubricVersion         string       `json:"rubric_version,omitempty"`
	IdempotencyKey        string       `json:"idempotency_key,omitempty"`
	MaxChargeMicrocredits int64        `json:"max_charge_microcredits,omitempty"`
}

// SceneJudgement is the validated output of the scene step.
type SceneJudgement struct {
	Scene      string  `json:"scene"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason"`
}

// Box is a normalized image region: x,y,width,height are all in [0,1] and the
// box lies completely inside the image.
type Box struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Location is either a normalized box or a global (whole image) statement.
type Location struct {
	Scope string `json:"scope"`
	Box   *Box   `json:"box,omitempty"`
}

// Strength is one verified positive observation.
type Strength struct {
	Dimension string `json:"dimension"`
	Title     string `json:"title"`
	Reason    string `json:"reason"`
}

// Finding is one priority issue with evidence, reason, location, next step and
// the way to recheck the fix.
type Finding struct {
	ID        string   `json:"id"`
	Dimension string   `json:"dimension"`
	Severity  string   `json:"severity"`
	Title     string   `json:"title"`
	Reason    string   `json:"reason"`
	Evidence  string   `json:"evidence"`
	Location  Location `json:"location"`
	NextStep  string   `json:"next_step"`
	Recheck   string   `json:"recheck"`
}

// DimensionReview is the validated output of one specialized review step.
type DimensionReview struct {
	Dimension string     `json:"dimension"`
	Verdict   string     `json:"verdict"`
	Summary   string     `json:"summary,omitempty"`
	Strengths []Strength `json:"strengths,omitempty"`
	Issues    []Finding  `json:"issues,omitempty"`
}

// Suggestion is the actionable projection of one priority issue.
type Suggestion struct {
	IssueID string `json:"issue_id"`
	Action  string `json:"next_step"`
	Recheck string `json:"recheck"`
}

// ReportSummary is the deterministic aggregate of all specialized reviews.
type ReportSummary struct {
	Verdict       string `json:"verdict"`
	Overall       string `json:"overall"`
	CriticalCount int    `json:"critical_count"`
	MajorCount    int    `json:"major_count"`
	MinorCount    int    `json:"minor_count"`
}

// ReportPayload is the immutable report body. It contains text and normalized
// coordinates only: no image bytes, temporary URLs or credentials.
type ReportPayload struct {
	SchemaVersion  string            `json:"schema_version"`
	RubricVersion  string            `json:"rubric_version"`
	Intent         ReviewIntent      `json:"intent"`
	Scene          SceneJudgement    `json:"scene"`
	Reviews        []DimensionReview `json:"reviews"`
	Strengths      []Strength        `json:"strengths"`
	PriorityIssues []Finding         `json:"priority_issues"`
	Suggestions    []Suggestion      `json:"suggestions"`
	Summary        ReportSummary     `json:"summary"`
}

// StepReference pins one review input for a step without carrying any URL.
type StepReference struct {
	InputID     string `json:"input_id"`
	Version     string `json:"version"`
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	ContentType string `json:"content_type,omitempty"`
}

// StepInput is the persisted description of what a step was asked to do.
type StepInput struct {
	Kind          string          `json:"kind"`
	Dimension     string          `json:"dimension,omitempty"`
	Prompt        string          `json:"prompt"`
	RubricVersion string          `json:"rubric_version"`
	References    []StepReference `json:"references"`
}

// ReviewJob is one review attempt pinned to one source snapshot, rubric
// version and input fingerprint.
type ReviewJob struct {
	ID                    string       `json:"id"`
	OwnerUserID           string       `json:"owner_user_id"`
	Source                SourceRef    `json:"source"`
	InputFingerprint      string       `json:"input_fingerprint"`
	RubricVersion         string       `json:"rubric_version"`
	Intent                ReviewIntent `json:"intent"`
	MaxChargeMicrocredits int64        `json:"max_charge_microcredits,omitempty"`
	Status                string       `json:"status"`
	Revision              int64        `json:"revision"`
	ReportID              string       `json:"report_id,omitempty"`
	ErrorCode             string       `json:"error_code,omitempty"`
	CreatedAt             time.Time    `json:"created_at"`
	UpdatedAt             time.Time    `json:"updated_at"`
	FinishedAt            time.Time    `json:"finished_at,omitempty"`
	IdempotencyKey        string       `json:"-"`
	RequestHash           string       `json:"-"`
}

// ReviewStep is one scene or dimension step. It records its input, budget,
// ordinary task id, checkpoint and revisioned lifecycle.
type ReviewStep struct {
	ID                 string    `json:"id"`
	JobID              string    `json:"job_id"`
	OwnerUserID        string    `json:"owner_user_id"`
	Seq                int       `json:"seq"`
	Kind               string    `json:"kind"`
	Dimension          string    `json:"dimension,omitempty"`
	Status             string    `json:"status"`
	TaskID             string    `json:"task_id,omitempty"`
	IdempotencyKey     string    `json:"-"`
	InputFingerprint   string    `json:"input_fingerprint"`
	InputJSON          string    `json:"input_json"`
	ResultJSON         string    `json:"result_json,omitempty"`
	BudgetMicrocredits int64     `json:"budget_microcredits,omitempty"`
	Attempt            int       `json:"attempt"`
	Revision           int64     `json:"revision"`
	ErrorCode          string    `json:"error_code,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	FinishedAt         time.Time `json:"finished_at,omitempty"`
}

// ReportView is one report version plus its staleness against the current
// source snapshot and active rubric version.
type ReportView struct {
	CritiqueReport
	Stale        bool     `json:"stale"`
	StaleReasons []string `json:"stale_reasons,omitempty"`
}

// ReviewView is the persisted progress projection of one review.
type ReviewView struct {
	Review     ReviewJob    `json:"review"`
	Steps      []ReviewStep `json:"steps"`
	StepsDone  int          `json:"steps_done"`
	StepsTotal int          `json:"steps_total"`
	Report     *ReportView  `json:"report,omitempty"`
}

// AuthTarget is the narrow authorized object of one scope action.
type AuthTarget struct {
	Scope       ScopeRef `json:"scope"`
	OwnerUserID string   `json:"owner_user_id"`
}

// StepSubmission is the provider-neutral description of one ordinary
// Task/Generation step. The assembly adapter maps it onto the real task
// contract; critique never picks a provider, prices a call or opens billing.
type StepSubmission struct {
	JobID                 string          `json:"job_id"`
	StepID                string          `json:"step_id"`
	OwnerUserID           string          `json:"owner_user_id"`
	Kind                  string          `json:"kind"`
	Dimension             string          `json:"dimension,omitempty"`
	IdempotencyKey        string          `json:"idempotency_key"`
	Fingerprint           string          `json:"fingerprint"`
	RubricVersion         string          `json:"rubric_version"`
	Prompt                string          `json:"prompt"`
	References            []StepReference `json:"references"`
	MaxChargeMicrocredits int64           `json:"max_charge_microcredits,omitempty"`
}

// StepHandle is the durable receipt of one ordinary task submission.
type StepHandle struct {
	TaskID   string `json:"task_id"`
	OrderID  string `json:"order_id,omitempty"`
	Status   string `json:"status,omitempty"`
	Replayed bool   `json:"replayed,omitempty"`
}

// StepState is the normalized task snapshot the review engine reconciles.
// Adapter mapping from the final capability/task api.ControlPlane.Snapshot
// (api.TaskSnapshot) is purely mechanical:
//
//	TaskID               = snapshot.ID
//	Status               = normalize snapshot.Execution.Status
//	                       (queued|running|succeeded|failed|canceled)
//	Progress, Stage      = snapshot.Execution.Progress, snapshot.Execution.Stage
//	Error                = snapshot.Execution.Error
//	Result               = snapshot.Result (raw JSON produced by this step)
//	CancelRequested      = snapshot.Execution.CancelRequested
//	ProviderCancelStatus = snapshot.Execution.ProviderCancelStatus
type StepState struct {
	TaskID               string `json:"task_id"`
	Status               string `json:"status"`
	Progress             int    `json:"progress,omitempty"`
	Stage                string `json:"stage,omitempty"`
	Error                string `json:"error,omitempty"`
	Result               []byte `json:"result,omitempty"`
	CancelRequested      bool   `json:"cancel_requested,omitempty"`
	ProviderCancelStatus string `json:"provider_cancel_status,omitempty"`
}

// StepCancelResult is the task-side answer to a cancel request. Adapter
// mapping from capability/task ControlPlane.CancelTask(principal, taskID,
// reason) (api.Handle, error):
//
//   - Handle{Status:"canceled"} (queued, expired lease or replayed canceled):
//     Canceled=true, Status=TaskCanceled, CancelRequested=true.
//   - Handle{Status:"running", CancelRequested:true} (live lease, durable cancel
//     request only): Canceled=false, Status=TaskRunning, CancelRequested=true,
//     ProviderCancelStatus passed through. The step is NOT terminal yet; the
//     review keeps it submitted and a later SyncReview reconciles whether the
//     worker finishes (late result belongs to the original pinned job only) or
//     the task becomes canceled.
//   - Already succeeded/failed: CancelTask returns the terminal Handle together
//     with api.ErrConflict. The adapter maps Handle.Status to the normalized
//     terminal TaskSucceeded/TaskFailed state and returns StepCancelResult
//     without error, so CancelReview can record the checkpoint immediately.
//     (Returning the conflict error instead is also safe: the step stays
//     submitted for the next SyncReview reconcile.)
//   - Denied / not found / transport errors are returned as errors; the job is
//     already canceled, no step is dispatched, and later SyncReview reconciles.
type StepCancelResult struct {
	Canceled             bool   `json:"canceled"`
	Status               string `json:"status"`
	CancelRequested      bool   `json:"cancel_requested,omitempty"`
	ProviderCancelStatus string `json:"provider_cancel_status,omitempty"`
}
