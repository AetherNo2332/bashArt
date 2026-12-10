package bootstrap

import (
	"context"
	"yingce/backend/internal/timeline"
	timelineapp "yingce/backend/internal/timeline/application"
)

type renderClip = timeline.RenderClip
type renderTrack = timeline.RenderTrack
type renderProject = timeline.RenderProject
type renderSource = timeline.RenderSource
type renderSegment = timeline.RenderSegment
type renderSourceRecord = timeline.RenderSourceRecord
type aigcImplicitLabel = timeline.AIGCImplicitLabel

// renderPlan retains the local size method used by the rendering host.
type renderPlan timeline.RenderPlan

const (
	renderFitAuto          = timeline.RenderFitAuto
	renderFitPad           = timeline.RenderFitPad
	renderFitCrop          = timeline.RenderFitCrop
	AIGCPlatformPropagator = timeline.AIGCPlatformPropagator
	renderAIGCComment      = timeline.AIGCComment
)

var (
	mediaResourceID        = timeline.MediaResourceID
	buildRenderSubtitleSRT = timeline.BuildRenderSubtitleSRT
	normalizeRenderFit     = timeline.NormalizeRenderFit
	renderSegmentFit       = timeline.RenderSegmentFit
	renderFitFilter        = timeline.RenderFitFilter
	parseAIGCTag           = timeline.ParseAIGCTag
	aigcField              = timeline.AIGCField
	renderFadeFilters      = timeline.RenderFadeFilters
)

func buildRenderPlan(project renderProject) renderPlan {
	return renderPlan(timeline.BuildRenderPlan(project))
}

func (plan renderPlan) size() (int, int) {
	return timeline.RenderPlan(plan).Size()
}

func buildRenderFFmpegArgs(plan renderPlan, target string) []string {
	return timeline.BuildRenderFFmpegArgs(timeline.RenderPlan(plan), target)
}

func renderSourceRecords(plan renderPlan) []renderSourceRecord {
	return timeline.RenderSourceRecords(timeline.RenderPlan(plan))
}

func renderAIGCLabel(plan renderPlan) aigcImplicitLabel {
	return timeline.RenderAIGCLabel(timeline.RenderPlan(plan))
}

func renderAIGCJSON(plan renderPlan) string {
	return timeline.RenderAIGCJSON(timeline.RenderPlan(plan))
}

func planTotalSeconds(plan renderPlan) float64 {
	return timeline.PlanTotalSeconds(timeline.RenderPlan(plan))
}

const renderFfmpegEnv = "CANVAS_FFMPEG_PATH"

type timelineRenderOutput struct {
	timelineRenderResult
	Width   int                  `json:"width"`
	Height  int                  `json:"height"`
	Fit     string               `json:"fit"`
	AIGC    string               `json:"aigc,omitempty"`
	Sources []renderSourceRecord `json:"sources,omitempty"`
}

// renderAIGCTagMaxBytes 限制从来源文件读取的 AIGC 标签长度；超长视为无效，不写入结果。
const renderAIGCTagMaxBytes = 4096

type TimelineTranscriptionCreateRequest = timelineapp.TimelineTranscriptionCreateRequest
type TimelineRenderCreateRequest = timelineapp.TimelineRenderCreateRequest
type timelineRenderInput struct {
	ProjectID string        `json:"projectId"`
	Timeline  renderProject `json:"timeline"`
}
type timelineRenderResult struct {
	ResourceID  string `json:"resourceId"`
	FileName    string `json:"fileName"`
	Size        int64  `json:"size"`
	DurationMs  int64  `json:"durationMs"`
	SubtitleSRT string `json:"subtitleSrt,omitempty"`
}
type timelineTranscriptionInput struct {
	ResourceID string `json:"resourceId"`
	Language   string `json:"language"`
}
type timelineTranscriptionSegment = timeline.TranscriptionSegment
type timelineTranscriptionResult = timeline.TranscriptionResult

const whisperLangEnv = "CANVAS_WHISPER_BASE_URL"

var newWhisperClient = timeline.NewWhisperClient
var decodeWhisperVerboseJSON = timeline.DecodeWhisperVerboseJSON
var formatSRTTimestamp = timeline.FormatSRTTimestamp
var buildTimelineSRT = timeline.BuildSRT
var renderFfmpegBinary = timelineapp.RenderFFmpegBinary
var probeHasAudioStream = timelineapp.ProbeHasAudioStream
var renderSaveFailureMessage = timelineapp.RenderSaveFailureMessage
var renderFailureReason = timelineapp.RenderFailureReason
var prepareWhisperWav = timelineapp.PrepareWhisperWav
var extForMime = timelineapp.ExtForMime

func planDurationMs(plan renderPlan) int64 {
	var total int64
	for _, seg := range plan.Segments {
		total += seg.DurationMs
	}
	return total
}
func materializeRenderSources(ctx context.Context, s *Host, user string, plan *renderPlan) (string, func(), error) {
	value := timeline.RenderPlan(*plan)
	path, cleanup, err := timelineapp.MaterializeRenderSources(ctx, s.ResourceService, user, &value)
	*plan = renderPlan(value)
	return path, cleanup, err
}

var isTranscribableMime = timelineapp.IsTranscribableMime
