// Package api is the only public contract of modules/drama. Drama owns short
// drama works, chapters, episodes, characters, shots, paragraph scripts,
// prompts, cuts and production progress. Project ownership stays in
// modules/project and is reached only through the ProjectWriteGate port.
package api

import (
	"context"
	"time"
)

// Caller is the trusted subject, minted by the transport. Its fields are never
// decoded from a request body.
type Caller struct {
	UserID   string `json:"-"`
	TenantID string `json:"-"`
}

// KeyDramaEnabled is the policy settings switch that gates this surface. The
// key value is the durable row name and never changes; the Key prefix marks it
// as the single declaration of this policy key (G5-PS-KEY-SOURCE).
// A missing or unreadable switch is an error (fail closed).
const KeyDramaEnabled = "drama.enabled"

// Modes of a work: sample confirmation, per-episode confirmation, or fully
// automatic production.
const (
	ModeSampleConfirm  = "sample_confirm"
	ModeEpisodeConfirm = "episode_confirm"
	ModeAuto           = "auto"
)

// Limits fixed by the Drama plan. Chapter/episode text counts are Unicode
// code points (runes), never bytes.
const (
	MinChapters         = 1
	MaxChapters         = 3000
	MaxChapterChars     = 60000
	MaxBookChars        = 6000000
	MaxNameChars        = 80
	MaxEpisodeChapters  = 12
	MaxEpisodeChars     = 40000
	MinConcurrency      = 1
	MaxConcurrency      = 16
	DefaultConcurrency  = 4
	ProductionWindow    = 6
	MaxReferenceImages  = 20
	MinSegmentSeconds   = 4
	MaxSegmentSeconds   = 60
	MaxShotSeconds      = 60
	MinPromptChars      = 300
	MaxCondenseAttempts = 2
	DefaultPromptMax    = 2000
	MaxPromptMax        = 8000
	MaxExportZipBytes   = int64(8) << 30
	MaxCoverBytes       = int64(20) << 20
)

// Work lifecycle.
const (
	WorkDraft     = "draft"
	WorkRunning   = "running"
	WorkPaused    = "paused"
	WorkCompleted = "completed"
)

// Episode stages in dependency order: a change only rolls back to the
// earliest affected stage and keeps older cuts, marked stale.
const (
	StageScript  = "script"
	StagePrompt  = "prompt"
	StageConfirm = "confirm"
	StageVideo   = "video"
	StageRender  = "render"
	StageDone    = "done"
)

// Episode statuses.
const (
	EpisodePending        = "pending"
	EpisodeInProgress     = "in_progress"
	EpisodeWaitingConfirm = "waiting_confirm"
	EpisodeDone           = "done"
	EpisodeFailed         = "failed"
)

// Cut states. A stale cut is retained, never deleted.
const (
	CutCurrent = "current"
	CutStale   = "stale"
	CutClip    = "clip"
	CutFinal   = "final"
)

// Job kinds and states.
const (
	JobText        = "text"
	JobImage       = "image"
	JobVideo       = "video"
	JobRender      = "render"
	JobQueued      = "queued"
	JobDispatching = "dispatching"
	JobRunning     = "running"
	JobSucceeded   = "succeeded"
	JobFailed      = "failed"
	JobCanceled    = "canceled"
)

// Billing item states. The amounts are observed from Billing; Drama never
// computes a price.
const (
	BillingPending   = "pending"
	BillingSubmitted = "submitted"
	BillingAwaiting  = "awaiting_settlement"
	BillingSettled   = "settled"
	BillingRefunded  = "refunded"
	BillingUncertain = "uncertain"
)

// Confirmation scopes.
const (
	ScopeSample  = "sample"
	ScopeEpisode = "episode"
)

// Version subject kinds of the append-only drama_versions ledger.
const (
	VersionCharacter       = "character"
	VersionStyling         = "styling"
	VersionScript          = "script"
	VersionParagraphScript = "paragraph_script"
	VersionStoryboard      = "storyboard"
	VersionPrompt          = "prompt"
)

// Package directions and states.
const (
	PackageImport    = "import"
	PackageExport    = "export"
	PackagePending   = "pending"
	PackageRunning   = "running"
	PackageSucceeded = "succeeded"
	PackageFailed    = "failed"
)

// WorkSettings is the explicit per-work production configuration.
type WorkSettings struct {
	Title          string `json:"title"`
	AspectRatio    string `json:"aspect_ratio"`
	Language       string `json:"language"`
	Mode           string `json:"mode"`
	Concurrency    int    `json:"concurrency"`
	PromptMaxChars int    `json:"prompt_max_chars"`
}

// Work is a short drama work. ID is a work ID, never a project ID; ProjectID is
// either empty (independent work) or an explicitly bound project ID.
type Work struct {
	ID          string       `json:"id"`
	OwnerUserID string       `json:"-"`
	ProjectID   string       `json:"project_id,omitempty"`
	Settings    WorkSettings `json:"settings"`
	Status      string       `json:"status"`
	Phase       string       `json:"phase"`
	Revision    int          `json:"revision"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// ChapterInput is one imported chapter. Index is assigned from slice order.
type ChapterInput struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

// Chapter is one stored chapter (1-based Index inside its work).
type Chapter struct {
	ID        string    `json:"id"`
	WorkID    string    `json:"work_id"`
	Index     int       `json:"index"`
	Title     string    `json:"title"`
	Content   string    `json:"content,omitempty"`
	CharCount int       `json:"char_count"`
	CreatedAt time.Time `json:"created_at"`
}

// ChapterSummary omits the content for list views.
type ChapterSummary struct {
	ID        string `json:"id"`
	Index     int    `json:"index"`
	Title     string `json:"title"`
	CharCount int    `json:"char_count"`
}

// Episode is one episode of a work plus its persisted progress.
type Episode struct {
	ID                   string    `json:"id"`
	WorkID               string    `json:"work_id"`
	Index                int       `json:"index"`
	Title                string    `json:"title"`
	ChapterIndexes       []int     `json:"chapter_indexes"`
	CharCount            int       `json:"char_count"`
	Stage                string    `json:"stage"`
	Status               string    `json:"status"`
	ConfirmedFingerprint string    `json:"confirmed_fingerprint,omitempty"`
	ConfirmedAt          time.Time `json:"confirmed_at,omitempty"`
	PromptFingerprint    string    `json:"prompt_fingerprint,omitempty"`
	Revision             int       `json:"revision"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// Version is one immutable row of the drama version ledger. PayloadJSON holds
// the typed payload of its subject kind.
type Version struct {
	ID          string    `json:"id"`
	WorkID      string    `json:"work_id"`
	EpisodeID   string    `json:"episode_id,omitempty"`
	SubjectKind string    `json:"subject_kind"`
	SubjectID   string    `json:"subject_id"`
	Version     int       `json:"version"`
	PayloadJSON string    `json:"payload_json"`
	ContentHash string    `json:"content_hash"`
	CreatedAt   time.Time `json:"created_at"`
}

// Payload types stored in Version.PayloadJSON.
type CharacterPayload struct {
	Description string `json:"description"`
	Prompt      string `json:"prompt,omitempty"`
}

type StylingPayload struct {
	Styling          string `json:"styling"`
	ReferenceAssetID string `json:"reference_asset_id,omitempty"`
	ReferenceVersion int    `json:"reference_version,omitempty"`
}

type ScriptPayload struct {
	Content string `json:"content"`
}

type ParagraphScriptPayload struct {
	Content string `json:"content"`
}

// StoryboardShotInput is one shot definition inside a storyboard version.
// ShotID is filled by the domain: existing indexes keep their shot IDs.
type StoryboardShotInput struct {
	ShotID          string `json:"shot_id,omitempty"`
	Index           int    `json:"index"`
	ParagraphIndex  int    `json:"paragraph_index"`
	DurationSeconds int    `json:"duration_seconds"`
	Action          string `json:"action"`
	Camera          string `json:"camera,omitempty"`
	Dialogue        string `json:"dialogue,omitempty"`
}

type StoryboardPayload struct {
	Shots []StoryboardShotInput `json:"shots"`
}

type PromptPayload struct {
	Prompt           string `json:"prompt"`
	RefHeader        string `json:"ref_header,omitempty"`
	CondenseAttempts int    `json:"condense_attempts"`
}

// Character is a character owned by a work.
type Character struct {
	ID        string    `json:"id"`
	WorkID    string    `json:"work_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Paragraph is one script paragraph of an episode.
type Paragraph struct {
	ID        string    `json:"id"`
	WorkID    string    `json:"work_id"`
	EpisodeID string    `json:"episode_id"`
	Index     int       `json:"index"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}

// Shot is the current projection of one storyboard shot.
type Shot struct {
	ID              string    `json:"id"`
	WorkID          string    `json:"work_id"`
	EpisodeID       string    `json:"episode_id"`
	ParagraphID     string    `json:"paragraph_id,omitempty"`
	Index           int       `json:"index"`
	DurationSeconds int       `json:"duration_seconds"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ReferenceBinding pins one concrete asset version to a shot.
type ReferenceBinding struct {
	ID             string    `json:"id"`
	WorkID         string    `json:"work_id"`
	EpisodeID      string    `json:"episode_id"`
	ShotID         string    `json:"shot_id"`
	Kind           string    `json:"kind"`
	Role           string    `json:"role"`
	Ordinal        int       `json:"ordinal"`
	AssetID        string    `json:"asset_id"`
	AssetVersion   int       `json:"asset_version"`
	AssetVersionID string    `json:"asset_version_id,omitempty"`
	ResourceID     string    `json:"resource_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Cut is a rendered shot clip or an episode final cut. Old cuts are kept and
// marked stale when a dependency changes.
type Cut struct {
	ID              string    `json:"id"`
	WorkID          string    `json:"work_id"`
	EpisodeID       string    `json:"episode_id"`
	ShotID          string    `json:"shot_id,omitempty"`
	Kind            string    `json:"kind"`
	AssetID         string    `json:"asset_id"`
	AssetVersion    int       `json:"asset_version"`
	ResourceID      string    `json:"resource_id"`
	DurationMillis  int64     `json:"duration_millis"`
	State           string    `json:"state"`
	PromptVersionID string    `json:"prompt_version_id,omitempty"`
	SourceHash      string    `json:"source_hash,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Confirmation records a version-bound human confirmation.
type Confirmation struct {
	ID          string    `json:"id"`
	WorkID      string    `json:"work_id"`
	EpisodeID   string    `json:"episode_id"`
	Mode        string    `json:"mode"`
	Scope       string    `json:"scope"`
	Fingerprint string    `json:"fingerprint"`
	ConfirmedBy string    `json:"confirmed_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// Job is one unit of production work. Drama owns dependency, priority and
// idempotent claim; capability/task owns the execution lease.
type Job struct {
	ID               string             `json:"id"`
	WorkID           string             `json:"work_id"`
	EpisodeID        string             `json:"episode_id,omitempty"`
	ShotID           string             `json:"shot_id,omitempty"`
	Kind             string             `json:"kind"`
	Priority         int                `json:"priority"`
	State            string             `json:"state"`
	DependsOn        []string           `json:"depends_on,omitempty"`
	PinnedRefs       []ReferenceBinding `json:"pinned_refs,omitempty"`
	TaskID           string             `json:"task_id,omitempty"`
	IdempotencyKey   string             `json:"idempotency_key,omitempty"`
	InputHash        string             `json:"input_hash"`
	InputJSON        string             `json:"input_json,omitempty"`
	Attempt          int                `json:"attempt"`
	CondenseAttempts int                `json:"condense_attempts,omitempty"`
	FailReason       string             `json:"fail_reason,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	DispatchedAt     time.Time          `json:"dispatched_at,omitempty"`
	FinishedAt       time.Time          `json:"finished_at,omitempty"`
}

// BillingItem is Drama's ledger of one submitted generation cost item. Money
// fields are observed from Billing/Task snapshots, never computed here.
type BillingItem struct {
	ID                 string    `json:"id"`
	WorkID             string    `json:"work_id"`
	EpisodeID          string    `json:"episode_id,omitempty"`
	ShotID             string    `json:"shot_id,omitempty"`
	JobID              string    `json:"job_id"`
	Kind               string    `json:"kind"`
	TaskID             string    `json:"task_id,omitempty"`
	OrderID            string    `json:"order_id,omitempty"`
	State              string    `json:"state"`
	AmountMicrocredits int64     `json:"amount_microcredits"`
	InputHash          string    `json:"input_hash"`
	Attempt            int       `json:"attempt"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Receipt is one observed task/billing receipt. It applies only when its
// InputHash equals the job's current input hash; late receipts for older
// inputs are stored as not applied and never overwrite changed inputs.
type Receipt struct {
	ID                 string    `json:"id"`
	WorkID             string    `json:"work_id"`
	JobID              string    `json:"job_id"`
	BillingItemID      string    `json:"billing_item_id,omitempty"`
	OrderID            string    `json:"order_id,omitempty"`
	InputHash          string    `json:"input_hash"`
	ObservedStatus     string    `json:"observed_status"`
	AmountMicrocredits int64     `json:"amount_microcredits"`
	Applied            bool      `json:"applied"`
	CreatedAt          time.Time `json:"created_at"`
}

// Package is one import or export operation of a work.
type Package struct {
	ID           string    `json:"id"`
	WorkID       string    `json:"work_id"`
	OwnerUserID  string    `json:"-"`
	Direction    string    `json:"direction"`
	State        string    `json:"state"`
	ManifestJSON string    `json:"manifest_json"`
	ZipBytes     int64     `json:"zip_bytes"`
	CoverBytes   int64     `json:"cover_bytes"`
	ErrorText    string    `json:"error_text,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	FinishedAt   time.Time `json:"finished_at,omitempty"`
}

// ExportArtifact is one downloadable cut registered for an export package.
type ExportArtifact struct {
	ID           string    `json:"id"`
	WorkID       string    `json:"work_id"`
	PackageID    string    `json:"package_id"`
	EpisodeID    string    `json:"episode_id,omitempty"`
	CutID        string    `json:"cut_id,omitempty"`
	AssetID      string    `json:"asset_id"`
	AssetVersion int       `json:"asset_version"`
	ResourceID   string    `json:"resource_id"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

// ---- Requests ----

type CreateWorkRequest struct {
	Title          string `json:"title"`
	AspectRatio    string `json:"aspect_ratio"`
	Language       string `json:"language"`
	Mode           string `json:"mode"`
	Concurrency    int    `json:"concurrency"`
	PromptMaxChars int    `json:"prompt_max_chars"`
	ProjectID      string `json:"project_id,omitempty"`
}

type UpdateSettingsRequest struct {
	WorkID   string       `json:"work_id"`
	Revision int          `json:"revision"`
	Settings WorkSettings `json:"settings"`
}

type ImportChaptersRequest struct {
	WorkID   string         `json:"work_id"`
	Revision int            `json:"revision"`
	Chapters []ChapterInput `json:"chapters"`
}

type ImportResult struct {
	Work       Work             `json:"work"`
	Chapters   []ChapterSummary `json:"chapters"`
	TotalChars int              `json:"total_chars"`
}

type AutoSplitRequest struct {
	WorkID     string `json:"work_id"`
	PerEpisode int    `json:"per_episode"`
}

type EpisodeSelection struct {
	Index          int    `json:"index"`
	Title          string `json:"title"`
	ChapterIndexes []int  `json:"chapter_indexes"`
}

type CreateEpisodesRequest struct {
	WorkID   string             `json:"work_id"`
	Episodes []EpisodeSelection `json:"episodes"`
}

type WorkDetail struct {
	Work     Work             `json:"work"`
	Chapters []ChapterSummary `json:"chapters"`
	Episodes []Episode        `json:"episodes"`
}

type PutCharacterRequest struct {
	WorkID      string `json:"work_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
}

type PutStylingRequest struct {
	WorkID           string `json:"work_id"`
	CharacterID      string `json:"character_id"`
	Styling          string `json:"styling"`
	ReferenceAssetID string `json:"reference_asset_id,omitempty"`
	ReferenceVersion int    `json:"reference_version,omitempty"`
}

type SaveScriptRequest struct {
	WorkID    string `json:"work_id"`
	EpisodeID string `json:"episode_id"`
	Content   string `json:"content"`
}

type SaveParagraphsRequest struct {
	WorkID    string   `json:"work_id"`
	EpisodeID string   `json:"episode_id"`
	Titles    []string `json:"titles"`
}

type SaveParagraphScriptRequest struct {
	WorkID      string `json:"work_id"`
	EpisodeID   string `json:"episode_id"`
	ParagraphID string `json:"paragraph_id"`
	Content     string `json:"content"`
}

type SaveStoryboardRequest struct {
	WorkID    string                `json:"work_id"`
	EpisodeID string                `json:"episode_id"`
	Shots     []StoryboardShotInput `json:"shots"`
}

type SavePromptRequest struct {
	WorkID           string `json:"work_id"`
	ShotID           string `json:"shot_id"`
	Prompt           string `json:"prompt"`
	RefHeader        string `json:"ref_header,omitempty"`
	CondenseAttempts int    `json:"condense_attempts"`
}

type BindReferencesRequest struct {
	WorkID     string           `json:"work_id"`
	ShotID     string           `json:"shot_id"`
	References []ReferenceInput `json:"references"`
}

type ReferenceInput struct {
	Kind           string `json:"kind"`
	Role           string `json:"role"`
	Ordinal        int    `json:"ordinal"`
	AssetID        string `json:"asset_id"`
	AssetVersion   int    `json:"asset_version"`
	AssetVersionID string `json:"asset_version_id,omitempty"`
	ResourceID     string `json:"resource_id,omitempty"`
}

type ConfirmRequest struct {
	WorkID    string `json:"work_id"`
	EpisodeID string `json:"episode_id"`
	Scope     string `json:"scope"`
}

type AdvanceEpisodeRequest struct {
	WorkID    string `json:"work_id"`
	EpisodeID string `json:"episode_id"`
	ToStage   string `json:"to_stage"`
}

type EnqueueJobRequest struct {
	WorkID           string   `json:"work_id"`
	EpisodeID        string   `json:"episode_id,omitempty"`
	ShotID           string   `json:"shot_id,omitempty"`
	Kind             string   `json:"kind"`
	Priority         int      `json:"priority"`
	DependsOn        []string `json:"depends_on,omitempty"`
	InputJSON        string   `json:"input_json,omitempty"`
	InputHash        string   `json:"input_hash,omitempty"`
	Attempt          int      `json:"attempt,omitempty"`
	CondenseAttempts int      `json:"condense_attempts,omitempty"`
	// IdempotencyKey is optional. When set, enqueueing the same key for the
	// same owner replays the original job (same id, no second job); reusing the
	// key for a different request or another work is ErrConflict. Empty keeps
	// the legacy per-job generated key.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type DispatchItem struct {
	JobID  string `json:"job_id"`
	TaskID string `json:"task_id,omitempty"`
	Error  string `json:"error,omitempty"`
	Paused bool   `json:"paused,omitempty"`
}

type DispatchResult struct {
	WorkID  string         `json:"work_id"`
	Planned []string       `json:"planned"`
	Items   []DispatchItem `json:"items"`
}

// JobResultRequest asks Drama to reconcile one running job. TaskStatus,
// BillingStatus, TailFramePending, OrderID and AmountMicrocredits are accepted
// for wire compatibility only and are ignored: the Task snapshot bound to the
// job and the billing order bound to that task are the sole authorities.
type JobResultRequest struct {
	WorkID             string `json:"work_id"`
	JobID              string `json:"job_id"`
	InputHash          string `json:"input_hash"`
	TaskStatus         string `json:"task_status"`
	BillingStatus      string `json:"billing_status"`
	TailFramePending   bool   `json:"tail_frame_pending"`
	OrderID            string `json:"order_id,omitempty"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
}

type JobResultOutcome struct {
	Job          Job    `json:"job"`
	Deferred     bool   `json:"deferred"`
	Applied      bool   `json:"applied"`
	StaleReceipt bool   `json:"stale_receipt,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Cuts         []Cut  `json:"cuts,omitempty"`
}

// WorkAdvance is one whole-work progression step: reconcile running jobs from
// their task snapshots, then dispatch newly eligible queued jobs.
type WorkAdvance struct {
	WorkID   string             `json:"work_id"`
	Outcomes []JobResultOutcome `json:"outcomes,omitempty"`
	Dispatch DispatchResult     `json:"dispatch"`
}

type RecordCutRequest struct {
	WorkID          string `json:"work_id"`
	EpisodeID       string `json:"episode_id"`
	ShotID          string `json:"shot_id,omitempty"`
	Kind            string `json:"kind"`
	AssetID         string `json:"asset_id"`
	AssetVersion    int    `json:"asset_version"`
	ResourceID      string `json:"resource_id"`
	DurationMillis  int64  `json:"duration_millis"`
	PromptVersionID string `json:"prompt_version_id,omitempty"`
	SourceHash      string `json:"source_hash,omitempty"`
}

type PackageManifest struct {
	WorkID           string   `json:"work_id"`
	Title            string   `json:"title,omitempty"`
	EpisodeIDs       []string `json:"episode_ids,omitempty"`
	AssetIDs         []string `json:"asset_ids,omitempty"`
	CoverBytes       int64    `json:"cover_bytes,omitempty"`
	ZipBytes         int64    `json:"zip_bytes,omitempty"`
	SourceResourceID string   `json:"source_resource_id,omitempty"`
}

// EpisodeContext is the read-only episode view handed to D10 context menus.
type EpisodeContext struct {
	WorkID     string    `json:"work_id"`
	Episode    Episode   `json:"episode"`
	Shots      []Shot    `json:"shots"`
	Prompts    []Version `json:"prompts,omitempty"`
	Cuts       []Cut     `json:"cuts,omitempty"`
	ScriptHash string    `json:"script_hash,omitempty"`
}

// ResourceReferenceCheck is the delete-arbitration read projection: whether any
// durable Drama document still names one stored resource. It is a system-level
// existence check, not a caller-facing read: it takes no Caller, returns no
// content and grants nothing. The caller (capability/assets deletion
// arbitration) has already verified ownership and only uses the answer to
// decide whether physical deletion is safe.
//
// Durable references covered: shot reference bindings (resource_id), cuts,
// job pinned_refs_json, export artifacts and package manifests
// (source_resource_id / zip_resource_id). Retained stale cuts and historical
// jobs still count: those rows are deliberately kept and still name the
// resource. Any read or decode error is returned so deletion fails closed.
type ResourceReferenceCheck interface {
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}
