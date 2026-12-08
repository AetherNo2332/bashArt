package drama

import "testing"

func TestCountPlanVolume(t *testing.T) {
	settings := Settings{}.Normalized()
	plan := CountPlan(PlanInput{ChapterCount: 10, WordCount: 25000, Settings: settings, SegmentSeconds: 5})
	if plan.Episodes != 10 {
		t.Fatalf("episodes = %d, want 10", plan.Episodes)
	}
	if plan.SegmentsPerEpisode != 18 {
		t.Fatalf("segments per episode = %d, want 18", plan.SegmentsPerEpisode)
	}
	if plan.Videos != 180 {
		t.Fatalf("videos = %d, want 180", plan.Videos)
	}
	if plan.Images != 15 {
		t.Fatalf("images = %d, want 15", plan.Images)
	}
	if plan.Shots != plan.Episodes*settings.Storyboard.ShotTarget(settings.EpisodeSeconds) {
		t.Fatalf("shots = %d, want episodes * shot target", plan.Shots)
	}
	if plan.TextCalls != 192 {
		t.Fatalf("text calls = %d, want 192", plan.TextCalls)
	}
	if plan.DurationMinutes != 15 {
		t.Fatalf("duration minutes = %d, want 15", plan.DurationMinutes)
	}
}

func TestCountPlanChapterMode(t *testing.T) {
	settings := Settings{EpisodeMode: EpisodeModeChapter}.Normalized()
	settings.ChaptersPerEpisode = 2
	plan := CountPlan(PlanInput{ChapterCount: 10, WordCount: 25000, Settings: settings, SegmentSeconds: 5})
	if plan.Episodes != 5 {
		t.Fatalf("chapter mode episodes = %d, want 5", plan.Episodes)
	}

	override := CountPlan(PlanInput{ChapterCount: 10, WordCount: 25000, Settings: Settings{}.Normalized(), EpisodeMode: EpisodeModeChapter, SegmentSeconds: 5})
	if override.Episodes != 10 {
		t.Fatalf("request chapter mode episodes = %d, want 10", override.Episodes)
	}
}

func TestCountPlanFloors(t *testing.T) {
	settings := Settings{}.Normalized()
	plan := CountPlan(PlanInput{Settings: settings})
	if plan.Episodes != 1 {
		t.Fatalf("empty input episodes = %d, want 1", plan.Episodes)
	}
	if plan.SegmentsPerEpisode != 90 {
		t.Fatalf("zero segment seconds must fall back to one per episode, got %d", plan.SegmentsPerEpisode)
	}
}

func TestPlanCostRange(t *testing.T) {
	plan := Plan{TextCalls: 10, Images: 5, Videos: 20, SegmentsPerEpisode: 2}
	cost := plan.CostRange(Prices{Text: 10, Image: 100, Video: 1000})
	if cost.MinMicrocredits != 18540 {
		t.Fatalf("min = %d, want 18540", cost.MinMicrocredits)
	}
	if cost.MaxMicrocredits != 28840 {
		t.Fatalf("max = %d, want 28840", cost.MaxMicrocredits)
	}
	if cost.SampleMicrocredits != 2540 {
		t.Fatalf("sample = %d, want 2540", cost.SampleMicrocredits)
	}
	if zero := (Plan{}).CostRange(Prices{}); zero != (CostRange{}) {
		t.Fatalf("zero plan cost = %+v, want zero", zero)
	}
}
