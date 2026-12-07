package drama

import "math"

// Estimate is the planning arithmetic behind the cost preview. It is pure so
// the counts and the budget bounds can be tested without quoting or storage.

// PlanInput is everything the count arithmetic needs.
type PlanInput struct {
	ChapterCount int
	WordCount    int
	Settings     Settings
	// EpisodeMode overrides the settings value when the request carries one.
	EpisodeMode string
	// SegmentSeconds is the video model's target segment length; <=0 falls back
	// to one segment per episode.
	SegmentSeconds int
}

// Plan is the estimated production volume.
type Plan struct {
	Episodes           int
	Shots              int
	Images             int
	Videos             int
	TextCalls          int
	DurationMinutes    int
	SegmentsPerEpisode int
}

// CountPlan estimates episodes, shots, reference images, segment videos, text
// calls and duration from the source size. Counts are heuristics used for
// budgeting, not commitments.
func CountPlan(in PlanInput) Plan {
	settings := in.Settings
	chapters := max(in.ChapterCount, 1)
	words := max(in.WordCount, chapters*1000)
	// A vertical short-drama episode is about 90 seconds, matching 2000-3000
	// source characters; very short chapters scale the episode count down.
	episodes := int(math.Round(float64(words) / 2500 * 90 / float64(settings.EpisodeSeconds)))
	if mode := firstNonEmpty(settings.EpisodeMode, in.EpisodeMode); mode == EpisodeModeChapter {
		perEpisode := max(1, settings.ChaptersPerEpisode)
		episodes = (chapters + perEpisode - 1) / perEpisode
	}
	episodes = max(episodes, 1)
	segmentSeconds := max(in.SegmentSeconds, 1)
	segmentsPerEpisode := max(1, int(math.Ceil(float64(settings.EpisodeSeconds)/float64(segmentSeconds))))
	casts := min(60, 12+episodes/3)
	return Plan{
		Episodes:           episodes,
		Shots:              episodes * settings.Storyboard.ShotTarget(settings.EpisodeSeconds),
		Images:             casts,
		Videos:             episodes * segmentsPerEpisode,
		TextCalls:          1 + (chapters+9)/10 + episodes*(1+segmentsPerEpisode),
		DurationMinutes:    episodes * settings.EpisodeSeconds / 60,
		SegmentsPerEpisode: segmentsPerEpisode,
	}
}

// Prices are the per-call prices resolved by the quoting port. A zero price
// means the capability has no quote.
type Prices struct {
	Text  int64
	Image int64
	Video int64
}

// CostRange is the budget range: Min assumes no rework, Max leaves room for
// retries and reshoots, Sample is the first-episode sample cost.
type CostRange struct {
	MinMicrocredits    int64
	MaxMicrocredits    int64
	SampleMicrocredits int64
}

// CostRange applies prices to the plan counts.
func (p Plan) CostRange(prices Prices) CostRange {
	total := int64(p.TextCalls)*prices.Text + int64(p.Images)*prices.Image + int64(p.Videos)*prices.Video
	sample := prices.Text*int64(2+p.SegmentsPerEpisode) + int64(p.Images)*prices.Image + int64(p.SegmentsPerEpisode)*prices.Video
	return CostRange{
		MinMicrocredits:    total * 9 / 10,
		MaxMicrocredits:    total * 14 / 10,
		SampleMicrocredits: sample,
	}
}
