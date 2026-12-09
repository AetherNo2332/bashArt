package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/timeline"
)

type VideoProfile struct {
	Durations      production.DurationOptions
	PromptMaxChars int
}

func (p VideoProfile) maxSeconds() int {
	longest := p.Durations.Max
	for _, value := range p.Durations.Values {
		longest = max(longest, value)
	}
	return longest
}

type ImageRequest struct {
	Size       string
	Resolution string
	Issue      string
}

func (r ImageRequest) apply(config map[string]any) {
	if r.Size != "" {
		config["size"] = r.Size
	}
	if r.Resolution != "" {
		config["imageResolution"] = r.Resolution
	}
}

type TaskRequest struct {
	ProjectID      string
	Type           string
	Operation      string
	Prompt         string
	LogicalModelID string
	Model          string
	Input          json.RawMessage
}
type JobTarget struct {
	Kind      string
	EpisodeID string
	ShotID    string
	CastID    string
	Priority  int
	Label     string
	Payload   json.RawMessage
}
type TickState struct {
	Production *model.DramaProduction
	Project    *model.Project
	Settings   Settings
	Meta       *BibleMeta
	Casts      []model.DramaCast
	CastByID   map[string]*model.DramaCast
	Active     map[string]bool
	Running    map[string]int
	ImageSizes map[string]ImageRequest
	Submitting **model.DramaJob
}
type ModelHost interface {
	VideoProfile(ModelChoice) (VideoProfile, error)
	WritingSkill(string, *SkillRef, string) (*production.WritingSkill, error)
	ImageRequest(ModelChoice, string, string) ImageRequest
	ResourceReference(string, string, string) (json.RawMessage, error)
	SegmentHeader(Settings, SegmentDraft, model.DramaSegment, *model.DramaSegment, []model.DramaCast) string
	ImageRatioMismatch(int, int, string) bool
	RatioLabel(string) string
	ModelUnavailable(string, ModelChoice, string) error
}
type TaskHost interface {
	SubmitTask(*model.DramaJob, TaskRequest) (*model.Task, error)
	SubmitSegmentVideo(*model.DramaJob) (*model.Task, bool, error)
	ApplySegmentVideo(*model.DramaJob, *model.Task) error
	CreateRenderTask(*model.Project, timeline.RenderProject, *model.DramaJob) (*model.Task, bool, error)
	Enqueue(JobTarget) bool
	FailJob(*model.DramaJob, string) error
	RecordAttempt(*model.DramaJob, string, string, string, int64)
	BillingTotals(*model.DramaProduction) (repository.DramaBillingTotals, error)
	LegacyTaskHook() bool
}
type TailHost interface {
	StartTail(string, func() error) bool
	BackfillTail(string, model.DramaSegment) error
}

// Tick uses the caller's authorized production/workset; it never creates a second transaction path.
type Tick struct {
	repo       *repository.Repository
	production *model.DramaProduction
	project    *model.Project
	settings   Settings
	meta       *BibleMeta
	casts      []model.DramaCast
	castByID   map[string]*model.DramaCast
	active     map[string]bool
	running    map[string]int
	imageSizes map[string]ImageRequest
	submitting **model.DramaJob
	models     ModelHost
	tasks      TaskHost
	tails      TailHost
}

func NewTick(repo *repository.Repository, state TickState, models ModelHost, tasks TaskHost, tails TailHost) *Tick {
	return &Tick{repo: repo, production: state.Production, project: state.Project, settings: state.Settings, meta: state.Meta, casts: state.Casts, castByID: state.CastByID, active: state.Active, running: state.Running, imageSizes: state.ImageSizes, submitting: state.Submitting, models: models, tasks: tasks, tails: tails}
}

type ResultIssue struct{ Message string }

func (e *ResultIssue) Error() string { return e.Message }

type SyncDeferred struct{ cause error }

func (e *SyncDeferred) Error() string { return e.cause.Error() }
func (e *SyncDeferred) Unwrap() error { return e.cause }

type JobContinued struct{ TaskID string }

func (e *JobContinued) Error() string { return "作业继续运行：" + e.TaskID }

type RevisionPayload struct {
	Revision  int64 `json:"revision"`
	Seconds   int   `json:"seconds,omitempty"`
	MaxChars  int   `json:"maxChars,omitempty"`
	Condensed int   `json:"condensed,omitempty"`
}
type planPayload struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func encodeRevision(revision int64) string {
	raw, _ := json.Marshal(RevisionPayload{Revision: revision})
	return string(raw)
}
func jobKey(kind, episodeID, shotID, castID string) string {
	return kind + "|" + episodeID + "|" + shotID + "|" + castID
}
func segmentVideoChoice(segment model.DramaSegment, fallback ModelChoice) ModelChoice {
	return SegmentVideoChoice(segment, fallback)
}

const bibleSampleRunes = 40000
const budgetPauseReason = "已达到预算上限，提高预算后可继续"
const creditsReason = "积分不足，充值后点击继续制作"
