package drama

import (
	"strings"
	"testing"

	"yingce/backend/internal/production"
	"yingce/backend/internal/provider/text"
)

func TestSettingsNormalizedDefaults(t *testing.T) {
	settings := Settings{}.Normalized()
	if settings.AspectRatio != production.AspectRatios[0] {
		t.Fatalf("aspect ratio = %q, want default", settings.AspectRatio)
	}
	if settings.EpisodeSeconds <= 0 {
		t.Fatalf("episode seconds = %d, want positive default", settings.EpisodeSeconds)
	}
	if settings.ReviewMode != ReviewSample {
		t.Fatalf("review mode = %q, want %q", settings.ReviewMode, ReviewSample)
	}
	if settings.MediaMode != MediaAuto {
		t.Fatalf("media mode = %q, want legacy default %q", settings.MediaMode, MediaAuto)
	}
	if settings.VideoContinuity != ContinuityTailFrame {
		t.Fatalf("continuity = %q, want %q", settings.VideoContinuity, ContinuityTailFrame)
	}
	if settings.Concurrency != 4 {
		t.Fatalf("concurrency = %d, want 4", settings.Concurrency)
	}
	if settings.ChaptersPerEpisode != 0 {
		t.Fatalf("chapters per episode = %d, want 0 outside chapter mode", settings.ChaptersPerEpisode)
	}
}

func TestSettingsNormalizedClamps(t *testing.T) {
	settings := Settings{
		Concurrency:     99,
		ReferenceLimit:  99,
		VideoResolution: " auto ",
		VideoContinuity: "unknown",
		EpisodeMode:     EpisodeModeChapter,
		MediaMode:       MediaManual,
		ReviewMode:      ReviewEvery,
	}
	settings.ChaptersPerEpisode = 99
	normalized := settings.Normalized()
	if normalized.Concurrency != 16 {
		t.Fatalf("concurrency = %d, want 16", normalized.Concurrency)
	}
	if normalized.ReferenceLimit != MaxReferenceLimit {
		t.Fatalf("reference limit = %d, want %d", normalized.ReferenceLimit, MaxReferenceLimit)
	}
	if normalized.VideoResolution != "" {
		t.Fatalf("automatic resolution must clear, got %q", normalized.VideoResolution)
	}
	if normalized.VideoContinuity != ContinuityTailFrame {
		t.Fatalf("continuity = %q, want tail frame fallback", normalized.VideoContinuity)
	}
	if normalized.ChaptersPerEpisode != MaxChaptersPerEpisode {
		t.Fatalf("chapters per episode = %d, want %d", normalized.ChaptersPerEpisode, MaxChaptersPerEpisode)
	}
	if normalized.MediaMode != MediaManual || normalized.ReviewMode != ReviewEvery {
		t.Fatalf("explicit modes must survive: media=%q review=%q", normalized.MediaMode, normalized.ReviewMode)
	}

	negative := Settings{ReferenceLimit: -5}.Normalized()
	if negative.ReferenceLimit != 0 {
		t.Fatalf("negative reference limit = %d, want 0", negative.ReferenceLimit)
	}

	chapterOff := Settings{EpisodeMode: EpisodeModeAuto, ChaptersPerEpisode: 5}.Normalized()
	if chapterOff.ChaptersPerEpisode != 0 {
		t.Fatalf("auto mode must clear chapters per episode, got %d", chapterOff.ChaptersPerEpisode)
	}
}

func TestSettingsParallelVideo(t *testing.T) {
	if (Settings{VideoContinuity: ContinuityTailFrame}).ParallelVideo() {
		t.Fatal("tail frame must not be parallel")
	}
	if !(Settings{VideoContinuity: ContinuityParallel}).ParallelVideo() {
		t.Fatal("parallel must report parallel")
	}
}

func TestModelsSelection(t *testing.T) {
	base := ModelChoice{LogicalModelID: "base"}
	override := ModelChoice{ChannelID: "ch", ModelKey: "key"}
	models := Models{Text: base, Image: base, Video: base, BibleText: override, CharacterImage: override}

	if got := models.TextFor(StepBible); got != override {
		t.Fatalf("bible text = %+v, want override", got)
	}
	if got := models.TextFor(StepScript); got != base {
		t.Fatalf("script text = %+v, want base", got)
	}
	if got := models.ImageFor("character"); got != override {
		t.Fatalf("character image = %+v, want override", got)
	}
	if got := models.ImageFor("scene"); got != base {
		t.Fatalf("scene image = %+v, want base", got)
	}
	if got := models.ChoiceFor("video"); got != base {
		t.Fatalf("video choice = %+v, want base", got)
	}
	if got := models.ChoiceFor("audio"); !got.Empty() {
		t.Fatalf("unknown capability = %+v, want empty", got)
	}
}

func TestModelChoiceEmpty(t *testing.T) {
	cases := []struct {
		name  string
		value ModelChoice
		empty bool
	}{
		{"zero", ModelChoice{}, true},
		{"logical", ModelChoice{LogicalModelID: "l"}, false},
		{"channel without model", ModelChoice{ChannelID: "c"}, true},
		{"channel with model", ModelChoice{ChannelID: "c", ModelKey: "m"}, false},
	}
	for _, tc := range cases {
		if got := tc.value.Empty(); got != tc.empty {
			t.Fatalf("%s: empty = %v, want %v", tc.name, got, tc.empty)
		}
	}
}

func TestTextThinking(t *testing.T) {
	thinking := TextThinking{Bible: " high ", Plan: "", Script: "bogus"}
	if got := thinking.LevelFor(StepBible); got != "high" {
		t.Fatalf("bible level = %q, want high", got)
	}
	if got := thinking.LevelFor(StepPlan); got != text.IntentAuto {
		t.Fatalf("plan level = %q, want auto", got)
	}
	if err := thinking.Validate(); err == nil {
		t.Fatal("invalid level must fail validation")
	} else if _, ok := err.(*ValidationError); !ok {
		t.Fatalf("error type = %T, want *ValidationError", err)
	}
	valid := TextThinking{Bible: "low", Plan: text.IntentAuto, Script: text.IntentDeep, Prompt: ""}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid thinking rejected: %v", err)
	}
}

func TestNormalizeSkillRef(t *testing.T) {
	if NormalizeSkillRef(nil) != nil {
		t.Fatal("nil ref must stay nil")
	}
	if NormalizeSkillRef(&SkillRef{SkillName: "x"}) != nil {
		t.Fatal("ref without skill id must normalize to nil")
	}
	ref := NormalizeSkillRef(&SkillRef{SkillID: " s1 ", SkillName: " n "})
	if ref == nil || ref.SkillID != "s1" || ref.SkillName != "n" || ref.Path != "SKILL.md" {
		t.Fatalf("normalized ref = %+v", ref)
	}
}

func TestSettingsParseEncodeRoundTrip(t *testing.T) {
	encoded := EncodeSettings(Settings{MediaMode: MediaManual, ReviewMode: ReviewAuto, VideoContinuity: ContinuityParallel})
	parsed := ParseSettings(encoded)
	if parsed.MediaMode != MediaManual || parsed.ReviewMode != ReviewAuto || !parsed.ParallelVideo() {
		t.Fatalf("round trip lost settings: %+v", parsed)
	}
	broken := ParseSettings("{not json")
	if broken.ReviewMode != ReviewSample {
		t.Fatalf("broken blob must fall back to defaults, got %q", broken.ReviewMode)
	}
}

func TestParseBibleMeta(t *testing.T) {
	meta := ParseBibleMeta(`{"logline":"l","tone":"t","visualRules":"v"}`)
	if meta.Logline != "l" || meta.Tone != "t" || meta.VisualRules != "v" {
		t.Fatalf("meta = %+v", meta)
	}
	if ParseBibleMeta("bad").Logline != "" {
		t.Fatal("broken meta must decode empty")
	}
}

func TestIsAutomaticVideoResolution(t *testing.T) {
	for _, value := range []string{"", "auto", "default", "medium", "high", " HIGH "} {
		if !IsAutomaticVideoResolution(value) {
			t.Fatalf("%q must be automatic", value)
		}
	}
	for _, value := range []string{"720p", "1080p", "4k"} {
		if IsAutomaticVideoResolution(value) {
			t.Fatalf("%q must be concrete", value)
		}
	}
}

func TestSettingsVideoResolutionTruncated(t *testing.T) {
	long := strings.Repeat("1", 80)
	settings := Settings{VideoResolution: long}.Normalized()
	if !strings.HasPrefix(settings.VideoResolution, strings.Repeat("1", 32)) || !strings.HasSuffix(settings.VideoResolution, "...") {
		t.Fatalf("resolution = %q, want 32 runes plus ellipsis", settings.VideoResolution)
	}
}
