package drama

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestMediaHeld(t *testing.T) {
	manual := Settings{MediaMode: MediaManual}
	cases := []struct {
		name     string
		stage    string
		released bool
		want     bool
	}{
		{"prompts held", model.DramaEpisodePrompts, false, true},
		{"review held", model.DramaEpisodeReview, false, true},
		{"video held", model.DramaEpisodeVideo, false, true},
		{"script not held", model.DramaEpisodeScript, false, false},
		{"released", model.DramaEpisodePrompts, true, false},
	}
	for _, tc := range cases {
		episode := &model.DramaEpisode{Stage: tc.stage, MediaReleased: tc.released}
		if got := MediaHeld(manual, episode); got != tc.want {
			t.Fatalf("%s: media held = %v, want %v", tc.name, got, tc.want)
		}
	}
	if MediaHeld(Settings{MediaMode: MediaAuto}, &model.DramaEpisode{Stage: model.DramaEpisodePrompts}) {
		t.Fatal("auto media must never hold")
	}
	if MediaHeld(manual, nil) {
		t.Fatal("nil episode must not hold")
	}
}

func TestSampleAndReviewGates(t *testing.T) {
	sample := Settings{ReviewMode: ReviewSample}
	production := &model.DramaProduction{}
	if SampleBlocked(sample, production, &model.DramaEpisode{Number: 1}) {
		t.Fatal("episode 1 is the sample and must not block")
	}
	if !SampleBlocked(sample, production, &model.DramaEpisode{Number: 2}) {
		t.Fatal("episode 2 must wait for sample approval")
	}
	production.SampleApproved = true
	if SampleBlocked(sample, production, &model.DramaEpisode{Number: 2}) {
		t.Fatal("approved sample must not block")
	}

	every := Settings{ReviewMode: ReviewEvery}
	if !NeedsReview(every, &model.DramaEpisode{}) {
		t.Fatal("unapproved episode must need review")
	}
	if NeedsReview(every, &model.DramaEpisode{Approved: true}) {
		t.Fatal("approved episode must not need review")
	}
	if NeedsReview(Settings{ReviewMode: ReviewAuto}, &model.DramaEpisode{}) {
		t.Fatal("auto review must never block")
	}
}

func TestReviewCleared(t *testing.T) {
	settings := Settings{MediaMode: MediaManual, ReviewMode: ReviewSample}
	production := &model.DramaProduction{}
	held := &model.DramaEpisode{Number: 2, Stage: model.DramaEpisodeReview}
	if ReviewCleared(settings, production, held) {
		t.Fatal("held media must not clear review")
	}
	held.MediaReleased = true
	if ReviewCleared(settings, production, held) {
		t.Fatal("unapproved sample must not clear review")
	}
	production.SampleApproved = true
	if !ReviewCleared(settings, production, held) {
		t.Fatal("released media and approved sample must clear review")
	}
}

func TestFinalStaleReopen(t *testing.T) {
	if !FinalStaleReopen(&model.DramaEpisode{Stage: model.DramaEpisodeDone, FinalStale: true}) {
		t.Fatal("stale final cut must reopen")
	}
	if FinalStaleReopen(&model.DramaEpisode{Stage: model.DramaEpisodeDone}) {
		t.Fatal("fresh final cut must stay done")
	}
	if FinalStaleReopen(&model.DramaEpisode{Stage: model.DramaEpisodeVideo, FinalStale: true}) {
		t.Fatal("only done episodes reopen")
	}
}

func TestPromptReady(t *testing.T) {
	cases := []struct {
		name    string
		segment model.DramaSegment
		want    bool
	}{
		{"override", model.DramaSegment{VideoPromptOverride: " manual "}, true},
		{"model ready", model.DramaSegment{PromptStatus: model.DramaMediaReady, VideoPrompt: "prompt"}, true},
		{"ready without prompt", model.DramaSegment{PromptStatus: model.DramaMediaReady}, false},
		{"queued", model.DramaSegment{PromptStatus: model.DramaMediaQueued, VideoPrompt: "prompt"}, false},
	}
	for _, tc := range cases {
		if got := PromptReady(tc.segment); got != tc.want {
			t.Fatalf("%s: prompt ready = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSegmentVideoDoneAndWanted(t *testing.T) {
	done := model.DramaSegment{VideoStatus: model.DramaMediaReady, VideoResourceID: "v", TailFrameResourceID: "t"}
	if !SegmentVideoDone(done) {
		t.Fatal("ready clip with tail frame must be done")
	}
	missingTail := done
	missingTail.TailFrameResourceID = ""
	if SegmentVideoDone(missingTail) {
		t.Fatal("clip without tail frame is not done")
	}

	if !SegmentVideoWanted(model.DramaSegment{VideoStatus: model.DramaMediaQueued}, true) {
		t.Fatal("explicitly requested segment must be wanted")
	}
	if !SegmentVideoWanted(model.DramaSegment{}, false) {
		t.Fatal("empty status must be wanted in a full round")
	}
	if SegmentVideoWanted(model.DramaSegment{}, true) {
		t.Fatal("empty status must not be wanted in a requested-only round")
	}
	if SegmentVideoWanted(model.DramaSegment{VideoStatus: model.DramaMediaStale}, false) {
		t.Fatal("stale clips only regenerate on explicit request")
	}
}

func TestProductionWait(t *testing.T) {
	if got := ProductionWait(&model.DramaProduction{Status: model.DramaStatusPaused, PauseReason: "预算不足"}); got != "制作已暂停：预算不足" {
		t.Fatalf("paused reason = %q", got)
	}
	if got := ProductionWait(&model.DramaProduction{Status: model.DramaStatusPaused}); got != "制作已暂停" {
		t.Fatalf("paused = %q", got)
	}
	if got := ProductionWait(&model.DramaProduction{Status: model.DramaStatusDraft}); got == "" {
		t.Fatal("draft production must report a wait")
	}
	if got := ProductionWait(&model.DramaProduction{Status: model.DramaStatusRunning}); got != "" {
		t.Fatalf("running production wait = %q, want empty", got)
	}
	if got := ProductionWait(nil); got == "" {
		t.Fatal("missing production must report a wait")
	}
}

func TestVideoWaitReason(t *testing.T) {
	settings := Settings{MediaMode: MediaAuto, ReviewMode: ReviewAuto, VideoContinuity: ContinuityTailFrame}
	production := &model.DramaProduction{Status: model.DramaStatusRunning}
	episode := &model.DramaEpisode{Stage: model.DramaEpisodeVideo, Number: 1}
	ready := model.DramaSegment{SegmentIndex: 0, PromptStatus: model.DramaMediaReady, VideoPrompt: "p", VideoStatus: model.DramaMediaReady, VideoResourceID: "v", TailFrameResourceID: "t"}
	lookup := func(string) (model.DramaCast, bool) { return model.DramaCast{}, false }

	if got := VideoWaitReason(settings, &model.DramaProduction{Status: model.DramaStatusPaused}, episode, []model.DramaSegment{ready}, 0, nil, lookup); got == "" {
		t.Fatal("paused production must report a wait")
	}
	if got := VideoWaitReason(settings, production, &model.DramaEpisode{Stage: model.DramaEpisodeScript}, nil, 0, nil, lookup); got != "等待本集剧本完成" {
		t.Fatalf("script wait = %q", got)
	}
	if got := VideoWaitReason(Settings{MediaMode: MediaManual, ReviewMode: ReviewAuto}, production, &model.DramaEpisode{Stage: model.DramaEpisodeVideo}, nil, 0, nil, lookup); got != "本集尚未放行生图" {
		t.Fatalf("media hold wait = %q", got)
	}
	if got := VideoWaitReason(Settings{MediaMode: MediaAuto, ReviewMode: ReviewSample}, production, &model.DramaEpisode{Stage: model.DramaEpisodeVideo, Number: 2}, nil, 0, nil, lookup); got != "等待确认第 1 集样片" {
		t.Fatalf("sample wait = %q", got)
	}
	second := model.DramaSegment{SegmentIndex: 1, PromptStatus: model.DramaMediaReady, VideoPrompt: "p"}
	pending := model.DramaSegment{SegmentIndex: 0, PromptStatus: model.DramaMediaReady, VideoPrompt: "p", VideoStatus: model.DramaMediaRunning}
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{pending, second}, 1, nil, lookup); got != "等待上一段视频生成（需要它的最后一帧）" {
		t.Fatalf("tail frame wait = %q", got)
	}
	noPrompt := model.DramaSegment{SegmentIndex: 0}
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{noPrompt}, 0, nil, lookup); got != "等待本段视频提示词撰写完成" {
		t.Fatalf("prompt wait = %q", got)
	}
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{ready}, 5, nil, lookup); got != "剧情段不存在" {
		t.Fatalf("missing segment wait = %q", got)
	}
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{ready}, 0, nil, lookup); got != "" {
		t.Fatalf("ready segment wait = %q, want empty", got)
	}
}

func TestVideoWaitReasonReferencesInProgress(t *testing.T) {
	settings := Settings{MediaMode: MediaAuto, ReviewMode: ReviewAuto}
	production := &model.DramaProduction{Status: model.DramaStatusRunning}
	episode := &model.DramaEpisode{Stage: model.DramaEpisodeVideo, Number: 1}
	segment := model.DramaSegment{SegmentIndex: 0, PromptStatus: model.DramaMediaReady, VideoPrompt: "p"}
	shots := []model.DramaShot{{SegmentIndex: 0, CastIDsJSON: `["c1"]`}}
	cast := model.DramaCast{ID: "c1", Name: "主角", ImageStatus: model.DramaMediaRunning}
	lookup := func(id string) (model.DramaCast, bool) {
		if id == "c1" {
			return cast, true
		}
		return model.DramaCast{}, false
	}
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{segment}, 0, shots, lookup); got != "等待参考图生成：主角" {
		t.Fatalf("reference wait = %q", got)
	}
	cast.ImageStatus = model.DramaMediaFailed
	lookup = func(string) (model.DramaCast, bool) { return cast, true }
	if got := VideoWaitReason(settings, production, episode, []model.DramaSegment{segment}, 0, shots, lookup); got != "" {
		t.Fatalf("failed reference must not block, got %q", got)
	}
}

func TestReferencesInProgress(t *testing.T) {
	shots := []model.DramaShot{
		{SegmentIndex: 0, CastIDsJSON: `["c1","c3"]`, PropIDsJSON: `["p1"]`, SceneCastID: "s1"},
		{SegmentIndex: 1, CastIDsJSON: `["c2"]`},
	}
	casts := map[string]model.DramaCast{
		"c1": {ID: "c1", Name: "角色", ImageStatus: model.DramaMediaQueued},
		"c3": {ID: "c3", Name: "未请求", ImageStatus: ""},
		"p1": {ID: "p1", Name: "道具", ImageStatus: model.DramaMediaRunning},
		"s1": {ID: "s1", Name: "场景", ImageStatus: "", Locked: true},
		"c2": {ID: "c2", Name: "其他", ImageStatus: model.DramaMediaQueued},
	}
	lookup := func(id string) (model.DramaCast, bool) {
		cast, ok := casts[id]
		return cast, ok
	}
	names := ReferencesInProgress(0, shots, lookup, true)
	want := []string{"角色", "未请求", "道具"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	requestedOnly := ReferencesInProgress(0, shots, lookup, false)
	if len(requestedOnly) != 2 || requestedOnly[0] != "角色" || requestedOnly[1] != "道具" {
		t.Fatalf("requested-only names = %v, want [角色 道具]", requestedOnly)
	}
}
