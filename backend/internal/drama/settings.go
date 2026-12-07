package drama

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/production"
	"yingce/backend/internal/provider/text"
)

// ValidationError is a domain-level request validation failure. Transport
// layers map it to their own 4xx error; the domain never builds HTTP errors.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ModelChoice is one model the server can execute unattended: either a logical
// model or a system channel model. Custom channel keys live only in the
// browser, so they cannot drive the pipeline and never appear here.
type ModelChoice struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelID      string `json:"channelId,omitempty"`
	ModelKey       string `json:"modelKey,omitempty"`
	Label          string `json:"label,omitempty"`
	PriceLabel     string `json:"priceLabel,omitempty"`
}

// Empty reports whether the choice selects no model.
func (c ModelChoice) Empty() bool {
	return strings.TrimSpace(c.LogicalModelID) == "" && (strings.TrimSpace(c.ChannelID) == "" || strings.TrimSpace(c.ModelKey) == "")
}

// Models holds the three capabilities a production needs: text (adaptation,
// storyboard, segment prompts), image (character/prop/scene references) and
// video (per-segment clips). Step and reference-kind overrides fall back to the
// capability default when empty.
type Models struct {
	Text  ModelChoice `json:"text"`
	Image ModelChoice `json:"image"`
	Video ModelChoice `json:"video"`

	BibleText      ModelChoice `json:"bibleText"`
	ScriptText     ModelChoice `json:"scriptText"`
	PromptText     ModelChoice `json:"promptText"`
	CharacterImage ModelChoice `json:"characterImage"`
	PropImage      ModelChoice `json:"propImage"`
	SceneImage     ModelChoice `json:"sceneImage"`
}

// Text steps: bible extracts the production bible, plan splits chapters into
// episodes, script splits each episode into shots, prompt writes segment video
// prompts. Episode planning always uses the default text model.
const (
	StepBible  = "bible"
	StepPlan   = "plan"
	StepScript = "script"
	StepPrompt = "prompt"
)

// TextThinking is the per-step thinking level override.
type TextThinking struct {
	Bible  string `json:"bible,omitempty"`
	Plan   string `json:"plan,omitempty"`
	Script string `json:"script,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

// LevelFor is the thinking level a step actually requests; empty means auto.
func (t TextThinking) LevelFor(step string) string {
	var level string
	switch step {
	case StepBible:
		level = t.Bible
	case StepPlan:
		level = t.Plan
	case StepScript:
		level = t.Script
	case StepPrompt:
		level = t.Prompt
	}
	if strings.TrimSpace(level) == "" {
		return text.IntentAuto
	}
	return strings.TrimSpace(level)
}

// Validate checks every step's thinking level against the shared provider
// contract. The step name is included because the settings UI edits them
// separately.
func (t TextThinking) Validate() error {
	for step, level := range map[string]string{
		StepBible: t.Bible, StepPlan: t.Plan, StepScript: t.Script, StepPrompt: t.Prompt,
	} {
		if err := text.ValidateLevelRequest(level); err != nil {
			return &ValidationError{Message: "短剧" + step + "步骤的思考等级无效"}
		}
	}
	return nil
}

// SkillRef points at one skill file in the user's skill library, used as the
// writing method for a text step.
type SkillRef struct {
	SkillID   string `json:"skillId"`
	SkillName string `json:"skillName"`
	Path      string `json:"path"`
}

// NormalizeSkillRef trims and truncates the reference; no skill ID means the
// step is not configured.
func NormalizeSkillRef(value *SkillRef) *SkillRef {
	if value == nil {
		return nil
	}
	ref := SkillRef{SkillID: kernel.TruncateRunes(strings.TrimSpace(value.SkillID), 64), SkillName: kernel.TruncateRunes(strings.TrimSpace(value.SkillName), 120), Path: kernel.TruncateRunes(strings.TrimSpace(value.Path), 300)}
	if ref.SkillID == "" {
		return nil
	}
	if ref.Path == "" {
		ref.Path = "SKILL.md"
	}
	return &ref
}

// Settings is the production settings contract stored as JSON on the
// production row.
type Settings struct {
	production.Settings
	// PromptSkill empty means the built-in segment prompt format.
	PromptSkill *SkillRef `json:"promptSkill,omitempty"`
	// BibleSkill / ScriptSkill are the writing skills for asset extraction and
	// storyboard splitting; the output structure is always fixed by the system.
	BibleSkill   *SkillRef    `json:"bibleSkill,omitempty"`
	ScriptSkill  *SkillRef    `json:"scriptSkill,omitempty"`
	ReviewMode   string       `json:"reviewMode"`
	MediaMode    string       `json:"mediaMode"`
	Concurrency  int          `json:"concurrency"`
	Models       Models       `json:"models"`
	TextThinking TextThinking `json:"textThinking,omitempty"`
	// ReferenceLimit caps how many reference images one segment sends when
	// references are picked automatically; 0 means the video model's limit.
	ReferenceLimit int `json:"referenceLimit"`
	// EpisodeMode is chapter (fixed grouping, every ChaptersPerEpisode
	// chapters per episode) or auto (planned by the text model). Empty means the
	// production predates the setting; episode planning cannot change later.
	EpisodeMode        string `json:"episodeMode,omitempty"`
	ChaptersPerEpisode int    `json:"chaptersPerEpisode,omitempty"`
	// VideoContinuity is the segment chaining mode, see ContinuityTailFrame /
	// ContinuityParallel.
	VideoContinuity string `json:"videoContinuity"`
	// VideoResolution is the segment video resolution tier (720p, 1080p, ...);
	// empty means the model default.
	VideoResolution string `json:"videoResolution,omitempty"`
}

// Segment video chaining: tail_frame uses the previous clip's last frame as the
// next clip's first frame and generates within an episode in order; parallel
// generates every segment from references only, so a whole episode can be
// submitted at once.
const (
	ContinuityTailFrame = "tail_frame"
	ContinuityParallel  = "parallel"
)

// Generation pacing: manual runs text first and waits for the user to release
// images and videos; auto runs through to the final cut.
const (
	MediaManual = "manual"
	MediaAuto   = "auto"
)

// Review gates: sample approves episode 1 before the rest, every approves each
// episode's prompts, auto never interrupts.
const (
	ReviewSample = "sample"
	ReviewEvery  = "every"
	ReviewAuto   = "auto"
)

// Episode planning: auto lets the text model plan episodes, chapter groups
// fixed chapters per episode.
const (
	EpisodeModeAuto    = "auto"
	EpisodeModeChapter = "chapter"
)

const (
	// MaxChaptersPerEpisode caps how many chapters one episode merges.
	MaxChaptersPerEpisode = 12
	// EpisodeSourceRunes caps the merged source text of one episode; beyond it
	// the script prompt loses plot.
	EpisodeSourceRunes = 40000
	// MaxReferenceLimit caps the per-segment reference image setting.
	MaxReferenceLimit = 20
)

// ParallelVideo reports whether segment videos are independent: no waiting on
// the previous clip and no first frame.
func (s Settings) ParallelVideo() bool {
	return s.VideoContinuity == ContinuityParallel
}

// Normalized applies every default and clamp the pipeline relies on. It is the
// single source of truth for settings round-tripping.
func (s Settings) Normalized() Settings {
	s.Settings = s.Settings.Normalized()
	switch s.ReviewMode {
	case ReviewSample, ReviewEvery, ReviewAuto:
	default:
		s.ReviewMode = ReviewSample
	}
	if s.MediaMode != MediaManual {
		// Productions created before this setting ran fully automatic; keep that
		// behaviour, CreateDrama defaults new productions to manual.
		s.MediaMode = MediaAuto
	}
	s.PromptSkill = NormalizeSkillRef(s.PromptSkill)
	s.BibleSkill = NormalizeSkillRef(s.BibleSkill)
	s.ScriptSkill = NormalizeSkillRef(s.ScriptSkill)
	if s.Concurrency <= 0 {
		s.Concurrency = 4
	}
	if s.Concurrency > 16 {
		s.Concurrency = 16
	}
	s.ReferenceLimit = max(0, min(MaxReferenceLimit, s.ReferenceLimit))
	s.VideoResolution = kernel.TruncateRunes(strings.TrimSpace(s.VideoResolution), 32)
	if IsAutomaticVideoResolution(s.VideoResolution) {
		s.VideoResolution = ""
	}
	if s.VideoContinuity != ContinuityParallel {
		// Productions created before this setting always chained tail frames.
		s.VideoContinuity = ContinuityTailFrame
	}
	switch s.EpisodeMode {
	case EpisodeModeChapter, EpisodeModeAuto, "":
	default:
		s.EpisodeMode = EpisodeModeAuto
	}
	if s.EpisodeMode == EpisodeModeChapter {
		s.ChaptersPerEpisode = max(1, min(MaxChaptersPerEpisode, s.ChaptersPerEpisode))
	} else {
		s.ChaptersPerEpisode = 0
	}
	return s
}

// TextFor is the text model a step actually uses.
func (m Models) TextFor(step string) ModelChoice {
	var override ModelChoice
	switch step {
	case StepBible:
		override = m.BibleText
	case StepScript:
		override = m.ScriptText
	case StepPrompt:
		override = m.PromptText
	}
	if !override.Empty() {
		return override
	}
	return m.Text
}

// ImageFor is the image model a reference kind (character / prop / scene)
// actually uses.
func (m Models) ImageFor(kind string) ModelChoice {
	var override ModelChoice
	switch kind {
	case "character":
		override = m.CharacterImage
	case "prop":
		override = m.PropImage
	case "scene":
		override = m.SceneImage
	}
	if !override.Empty() {
		return override
	}
	return m.Image
}

// ChoiceFor is the capability default model.
func (m Models) ChoiceFor(capability string) ModelChoice {
	switch capability {
	case "text":
		return m.Text
	case "image":
		return m.Image
	case "video":
		return m.Video
	}
	return ModelChoice{}
}

// ParseSettings decodes a stored settings blob and normalizes it. A malformed
// blob yields normalized defaults rather than an error, matching the previous
// read path that must still render a broken production.
func ParseSettings(raw string) Settings {
	var settings Settings
	_ = json.Unmarshal([]byte(raw), &settings)
	return settings.Normalized()
}

// EncodeSettings normalizes and serializes settings for storage.
func EncodeSettings(settings Settings) string {
	encoded, _ := json.Marshal(settings.Normalized())
	return string(encoded)
}

// BibleMeta is the production bible summary kept on the production row.
type BibleMeta struct {
	Logline     string `json:"logline"`
	Tone        string `json:"tone"`
	VisualRules string `json:"visualRules"`
}

// ParseBibleMeta decodes the stored bible summary; a malformed blob yields an
// empty summary.
func ParseBibleMeta(raw string) BibleMeta {
	var meta BibleMeta
	_ = json.Unmarshal([]byte(raw), &meta)
	return meta
}

// IsAutomaticVideoResolution reports whether a resolution value means "let the
// model decide" rather than a concrete tier.
func IsAutomaticVideoResolution(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default", "medium", "high":
		return true
	default:
		return false
	}
}
