package drama

import (
	"strings"

	"yingce/backend/internal/model"
)

// Episode stage machine: script → segment prompts → review → segment videos →
// render → done. The predicates below are the only gates; the scheduler in app
// owns the transitions and the job queue.

// MediaHeld reports whether the user has not yet released this episode's
// references and segment videos in manual media mode.
func MediaHeld(settings Settings, e *model.DramaEpisode) bool {
	if e == nil {
		return false
	}
	return settings.MediaMode == MediaManual && !e.MediaReleased &&
		(e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo)
}

// SampleBlocked reports whether the episode waits for the first episode's
// sample approval in sample review mode.
func SampleBlocked(settings Settings, p *model.DramaProduction, e *model.DramaEpisode) bool {
	if e == nil {
		return false
	}
	return settings.ReviewMode == ReviewSample && p != nil && !p.SampleApproved && e.Number != 1
}

// NeedsReview reports whether the episode's prompts still wait for approval in
// per-episode review mode.
func NeedsReview(settings Settings, e *model.DramaEpisode) bool {
	if e == nil {
		return false
	}
	return settings.ReviewMode == ReviewEvery && !e.Approved
}

// ReviewCleared reports whether a reviewed episode may move on to videos.
func ReviewCleared(settings Settings, p *model.DramaProduction, e *model.DramaEpisode) bool {
	return !MediaHeld(settings, e) && !SampleBlocked(settings, p, e) && !NeedsReview(settings, e)
}

// FinalStaleReopen reports whether a finished episode must go back to the video
// stage because its final cut no longer matches the current segments.
func FinalStaleReopen(e *model.DramaEpisode) bool {
	return e != nil && e.Stage == model.DramaEpisodeDone && e.FinalStale
}

// PromptReady reports whether a segment's video prompt is usable: a manual
// override always counts, otherwise the model-written prompt must be ready.
func PromptReady(segment model.DramaSegment) bool {
	return strings.TrimSpace(segment.VideoPromptOverride) != "" ||
		(segment.PromptStatus == model.DramaMediaReady && strings.TrimSpace(segment.VideoPrompt) != "")
}

// SegmentVideoDone reports whether a segment clip and its tail frame exist.
func SegmentVideoDone(segment model.DramaSegment) bool {
	return segment.VideoStatus == model.DramaMediaReady && segment.VideoResourceID != "" && segment.TailFrameResourceID != ""
}

// SegmentVideoWanted reports whether this round should submit the segment.
// Edits mark media stale, so stale clips are only regenerated on explicit
// request; requestedOnly restricts the round to segments the user asked for.
func SegmentVideoWanted(segment model.DramaSegment, requestedOnly bool) bool {
	return segment.VideoStatus == model.DramaMediaQueued || (!requestedOnly && segment.VideoStatus == "")
}

// ProductionWait explains why a production is not scheduling right now; an
// empty string means it is running.
func ProductionWait(p *model.DramaProduction) string {
	if p == nil {
		return "制作不存在"
	}
	switch {
	case p.Status == model.DramaStatusPaused:
		if reason := strings.TrimSpace(p.PauseReason); reason != "" {
			return "制作已暂停：" + reason
		}
		return "制作已暂停"
	case p.Status != model.DramaStatusRunning:
		return "制作未在运行，点“继续制作”后开始"
	}
	return ""
}

// VideoWaitReason explains why segment index cannot be submitted yet; an empty
// string means the scheduler will submit it. The scheduler and the production
// detail page share this function so the displayed reason is the real blocker.
func VideoWaitReason(settings Settings, p *model.DramaProduction, e *model.DramaEpisode, segments []model.DramaSegment, index int, shots []model.DramaShot, lookup func(string) (model.DramaCast, bool)) string {
	if wait := ProductionWait(p); wait != "" {
		return wait
	}
	switch {
	case e.Stage == model.DramaEpisodeQueued || e.Stage == model.DramaEpisodeScript:
		return "等待本集剧本完成"
	case MediaHeld(settings, e):
		return "本集尚未放行生图"
	case settings.ReviewMode == ReviewSample && p != nil && !p.SampleApproved && e.Number != 1:
		return "等待确认第 1 集样片"
	}
	if index < 0 || index >= len(segments) {
		return "剧情段不存在"
	}
	if index > 0 && !settings.ParallelVideo() && !SegmentVideoDone(segments[index-1]) {
		return "等待上一段视频生成（需要它的最后一帧）"
	}
	if !PromptReady(segments[index]) {
		return "等待本段视频提示词撰写完成"
	}
	// References still generating will be queued by the scheduler when images
	// are automatic or released, so the segment has to wait for them.
	requested := settings.MediaMode != MediaManual || (p != nil && p.AssetsReleased)
	if names := ReferencesInProgress(segments[index].SegmentIndex, shots, lookup, requested); len(names) > 0 {
		return "等待参考图生成：" + strings.Join(names, "、")
	}
	return ""
}

// ReferencesInProgress returns the names of referenced settings still
// generating. Waiting on them improves character consistency; failed, locked or
// never-requested references stop blocking and fall back to text descriptions.
func ReferencesInProgress(segmentIndex int, shots []model.DramaShot, lookup func(string) (model.DramaCast, bool), unrequestedQueued bool) []string {
	names := []string{}
	seen := map[string]bool{}
	for _, shot := range shots {
		if shot.SegmentIndex != segmentIndex {
			continue
		}
		for _, id := range ShotCastIDs(shot) {
			cast, ok := lookup(id)
			if !ok || seen[id] || cast.Locked {
				continue
			}
			seen[id] = true
			if cast.ImageStatus == model.DramaMediaQueued || cast.ImageStatus == model.DramaMediaRunning || (cast.ImageStatus == "" && unrequestedQueued) {
				names = append(names, cast.Name)
			}
		}
	}
	return names
}
