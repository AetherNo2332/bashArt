package app

import "yingce/backend/internal/timeline"

// 时间线渲染计划已整体下沉到 internal/timeline。本文件只保留 app 调用方与
// 既有测试依赖的本地名称，计算、DTO 与渲染产物合同都由 timeline 包维护。

type renderClip = timeline.RenderClip
type renderTrack = timeline.RenderTrack
type renderProject = timeline.RenderProject
type renderSource = timeline.RenderSource
type renderSegment = timeline.RenderSegment
type renderSourceRecord = timeline.RenderSourceRecord
type aigcImplicitLabel = timeline.AIGCImplicitLabel

// renderPlan 保留本地定义，供既有调用方继续使用 plan.size() 与结构体字面量。
type renderPlan timeline.RenderPlan

const (
	renderFitAuto          = timeline.RenderFitAuto
	renderFitPad           = timeline.RenderFitPad
	renderFitCrop          = timeline.RenderFitCrop
	AIGCPlatformPropagator = timeline.AIGCPlatformPropagator
	renderAIGCComment      = timeline.AIGCComment
)

func buildRenderPlan(project renderProject) renderPlan {
	return renderPlan(timeline.BuildRenderPlan(project))
}

func mediaResourceID(clip renderClip) (string, bool) {
	return timeline.MediaResourceID(clip)
}

func buildRenderSubtitleSRT(project renderProject) string {
	return timeline.BuildRenderSubtitleSRT(project)
}

func (plan renderPlan) size() (int, int) {
	return timeline.RenderPlan(plan).Size()
}

func buildRenderFFmpegArgs(plan renderPlan, target string) []string {
	return timeline.BuildRenderFFmpegArgs(timeline.RenderPlan(plan), target)
}

func normalizeRenderFit(value string) string {
	return timeline.NormalizeRenderFit(value)
}

func renderSegmentFit(mode string, source *renderSource, width int, height int) string {
	return timeline.RenderSegmentFit(mode, source, width, height)
}

func renderFitFilter(fit string, width int, height int) string {
	return timeline.RenderFitFilter(fit, width, height)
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

func parseAIGCTag(raw string) (map[string]any, bool) {
	return timeline.ParseAIGCTag(raw)
}

func aigcField(fields map[string]any, key string) string {
	return timeline.AIGCField(fields, key)
}

func planTotalSeconds(plan renderPlan) float64 {
	return timeline.PlanTotalSeconds(timeline.RenderPlan(plan))
}

func renderFadeFilters(clip renderClip, duration float64) string {
	return timeline.RenderFadeFilters(clip, duration)
}
