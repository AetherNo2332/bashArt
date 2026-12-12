package drama

import (
	"sort"

	"yingce/backend/internal/model"
)

// Dispatch pools: text (bible, planning, script, segment prompts), image
// (reference images), video (segment clips) and render (final cut) count their
// concurrency separately. A segment clip runs for minutes upstream, so sharing
// one pool would block prompts and reference images behind it.
const (
	PoolText   = "text"
	PoolImage  = "image"
	PoolVideo  = "video"
	PoolRender = "render"
)

var poolLabels = map[string]string{PoolText: "文字", PoolImage: "参考图", PoolVideo: "段视频", PoolRender: "成片合成"}

// PoolFor maps a drama job kind to its dispatch pool.
func PoolFor(kind string) string {
	switch kind {
	case model.DramaJobCastImage:
		return PoolImage
	case model.DramaJobSegmentVideo:
		return PoolVideo
	case model.DramaJobRender:
		return PoolRender
	}
	return PoolText
}

// PoolLabel is the user-facing pool name used in queue explanations.
func PoolLabel(pool string) string {
	return poolLabels[pool]
}

// Job priority: production-wide work (bible, planning, reference images) comes
// first; per-episode work sorts by episode number, and inside one episode by
// 成片 > 剧本 > 段提示词 > 段视频.
const (
	PriorityBible     = 30_000_000
	PriorityPlan      = 20_000_000
	PriorityCastImage = 10_100_000

	RankRender = 900
	RankScript = 800
	RankPrompt = 700
	RankVideo  = 300
	// rankSegmentSpan keeps the segment order inside one episode from crossing
	// into the neighbouring job rank.
	rankSegmentSpan = 299
)

// EpisodePriority is the priority of one job rank in episode number; smaller
// episode numbers win and every episode occupies a 1000-wide band.
func EpisodePriority(rank int, number int) int {
	return (10000-min(max(number, 1), 9999))*1000 + rank
}

// SegmentPriority makes earlier segments of the same episode and rank submit
// first.
func SegmentPriority(rank int, number int, segmentIndex int) int {
	return EpisodePriority(rank, number) - min(max(segmentIndex, 0), rankSegmentSpan)
}

// CastImagePriority keeps reference images in cast order.
func CastImagePriority(position int) int {
	return PriorityCastImage - min(max(position, 0), 99_999)
}

// SortJobsForDispatch orders a queue: higher priority first, then older first.
func SortJobsForDispatch(jobs []model.DramaJob) {
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].Priority != jobs[j].Priority {
			return jobs[i].Priority > jobs[j].Priority
		}
		return jobs[i].CreatedAt.Before(jobs[j].CreatedAt)
	})
}
