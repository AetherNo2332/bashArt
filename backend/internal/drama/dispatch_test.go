package drama

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestPoolForMapsJobKinds(t *testing.T) {
	cases := map[string]string{
		model.DramaJobCastImage:     PoolImage,
		model.DramaJobSegmentVideo:  PoolVideo,
		model.DramaJobRender:        PoolRender,
		model.DramaJobBible:         PoolText,
		model.DramaJobPlan:          PoolText,
		model.DramaJobScript:        PoolText,
		model.DramaJobSegmentPrompt: PoolText,
	}
	for kind, want := range cases {
		if got := PoolFor(kind); got != want {
			t.Fatalf("PoolFor(%q) = %q, want %q", kind, got, want)
		}
	}
	for _, pool := range []string{PoolText, PoolImage, PoolVideo, PoolRender} {
		if PoolLabel(pool) == "" {
			t.Fatalf("PoolLabel(%q) is empty", pool)
		}
	}
}

// 作品级工作排在单集工作之前；集号小的整体优先；同集内 成片 > 剧本 > 段提示词 > 段视频，段序在同类内递增。
func TestJobPriorityOrdering(t *testing.T) {
	ordered := []int{
		PriorityBible,
		PriorityPlan,
		PriorityCastImage,
		EpisodePriority(RankRender, 1),
		EpisodePriority(RankScript, 1),
		EpisodePriority(RankPrompt, 1),
		SegmentPriority(RankPrompt, 1, 1),
		EpisodePriority(RankVideo, 1),
		SegmentPriority(RankVideo, 1, 1),
		EpisodePriority(RankRender, 2),
	}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1] < ordered[i] {
			t.Fatalf("priority %d (%d) must not sort after %d (%d)", i-1, ordered[i-1], i, ordered[i])
		}
	}
	if CastImagePriority(0) <= CastImagePriority(3) {
		t.Fatal("earlier casts must win")
	}
}

func TestSortJobsForDispatchPriorityThenAge(t *testing.T) {
	now := time.Now()
	jobs := []model.DramaJob{
		{ID: "low", Priority: 10, CreatedAt: now.Add(-time.Hour)},
		{ID: "high-new", Priority: 20, CreatedAt: now},
		{ID: "high-old", Priority: 20, CreatedAt: now.Add(-time.Minute)},
	}
	SortJobsForDispatch(jobs)
	want := []string{"high-old", "high-new", "low"}
	for i, id := range want {
		if jobs[i].ID != id {
			t.Fatalf("position %d = %q, want %q (order %v)", i, jobs[i].ID, id, jobs)
		}
	}
}
