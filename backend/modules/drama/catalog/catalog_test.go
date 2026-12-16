package catalog

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestValidateSettingsAppliesDefaults(t *testing.T) {
	got, err := ValidateSettings(api.WorkSettings{Title: "短剧"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != api.ModeEpisodeConfirm || got.Concurrency != api.DefaultConcurrency ||
		got.AspectRatio != "9:16" || got.Language != "zh-CN" || got.PromptMaxChars != api.DefaultPromptMax {
		t.Fatalf("defaults not applied: %+v", got)
	}
	if _, err := ValidateSettings(api.WorkSettings{Title: "短剧", Mode: "wild"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown mode must be invalid, got %v", err)
	}
	_, err = ValidateSettings(api.WorkSettings{Title: "短剧", Concurrency: 17})
	var le *api.LimitError
	if !errors.As(err, &le) || le.Field != "concurrency" || le.Limit != 16 {
		t.Fatalf("expected located concurrency limit, got %v", err)
	}
}

func TestValidateTitleBounds(t *testing.T) {
	if err := ValidateTitle(strings.Repeat("字", 80)); err != nil {
		t.Fatalf("80 runes must pass: %v", err)
	}
	var le *api.LimitError
	err := ValidateTitle(strings.Repeat("字", 81))
	if !errors.As(err, &le) || le.Field != "name" || le.Limit != 80 || le.Actual != 81 {
		t.Fatalf("expected name limit error, got %v", err)
	}
	if err := ValidateTitle("  "); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank title must be invalid, got %v", err)
	}
}

func TestValidateChapterInputsLocatesOverLimit(t *testing.T) {
	ok := []api.ChapterInput{{Title: "一", Content: "正文"}}
	total, err := ValidateChapterInputs(ok)
	if err != nil || total != 2 {
		t.Fatalf("valid import failed: total=%d err=%v", total, err)
	}
	if _, err := ValidateChapterInputs(nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty import must be invalid, got %v", err)
	}
	tooMany := make([]api.ChapterInput, 3001)
	for i := range tooMany {
		tooMany[i] = api.ChapterInput{Content: "x"}
	}
	var le *api.LimitError
	if _, err := ValidateChapterInputs(tooMany); !errors.As(err, &le) || le.Field != "chapters" || le.Limit != 3000 {
		t.Fatalf("expected chapter count limit, got %v", err)
	}

	chapters := []api.ChapterInput{{Content: "短"}, {Content: strings.Repeat("长", 60001)}}
	_, err = ValidateChapterInputs(chapters)
	if !errors.As(err, &le) || le.Field != "chapter_chars" || le.Index != 2 || le.Limit != 60000 || le.Actual != 60001 {
		t.Fatalf("expected located chapter limit, got %v", err)
	}

	book := make([]api.ChapterInput, 101)
	for i := range book {
		book[i] = api.ChapterInput{Content: strings.Repeat("字", 60000)}
	}
	_, err = ValidateChapterInputs(book)
	if !errors.As(err, &le) || le.Field != "book_chars" || le.Index != 101 || le.Limit != 6000000 {
		t.Fatalf("expected located book limit, got %v", err)
	}
}

func TestAutoSplitRespectsChapterAndCharCaps(t *testing.T) {
	small := make([]api.Chapter, 25)
	for i := range small {
		small[i] = api.Chapter{Index: i + 1, Content: "十个字十个字十个字十"}
	}
	groups, err := AutoSplit(small, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 3 || len(groups[0]) != 10 || len(groups[1]) != 10 || len(groups[2]) != 5 {
		t.Fatalf("unexpected groups: %v", groups)
	}
	if groups[2][0] != 21 || groups[2][4] != 25 {
		t.Fatalf("chapter indexes must be preserved: %v", groups[2])
	}

	big := []api.Chapter{{Index: 1, Content: strings.Repeat("字", 30000)}, {Index: 2, Content: strings.Repeat("字", 30000)}}
	groups, err = AutoSplit(big, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("30000+30000 exceeds 40000 per episode: %v", groups)
	}

	tooBig := []api.Chapter{{Index: 1, Content: "short"}, {Index: 2, Content: strings.Repeat("字", 40001)}}
	var le *api.LimitError
	_, err = AutoSplit(tooBig, 12)
	if !errors.As(err, &le) || le.Field != "episode_chars" || le.Index != 2 || le.Limit != 40000 {
		t.Fatalf("expected located episode char limit, got %v", err)
	}
	if _, err := AutoSplit(small, 13); !errors.As(err, &le) || le.Field != "episode_chapters" {
		t.Fatalf("expected per-episode chapter limit, got %v", err)
	}
}

func TestValidateEpisodeSelection(t *testing.T) {
	chapters := []api.Chapter{
		{Index: 1, Content: "aaaa"}, {Index: 2, Content: "bbbb"}, {Index: 3, Content: "cccc"},
	}
	total, err := ValidateEpisodeSelection(chapters, []int{1, 3})
	if err != nil || total != 8 {
		t.Fatalf("valid selection failed: total=%d err=%v", total, err)
	}
	if _, err := ValidateEpisodeSelection(chapters, []int{1, 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate chapter must be rejected, got %v", err)
	}
	if _, err := ValidateEpisodeSelection(chapters, []int{9}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown chapter must be rejected, got %v", err)
	}
	thirteen := make([]int, 13)
	for i := range thirteen {
		thirteen[i] = i + 1
	}
	var le *api.LimitError
	if _, err := ValidateEpisodeSelection(chapters, thirteen); !errors.As(err, &le) || le.Field != "episode_chapters" {
		t.Fatalf("expected chapter count limit, got %v", err)
	}
	long := []api.Chapter{{Index: 1, Content: strings.Repeat("字", 40001)}}
	if _, err := ValidateEpisodeSelection(long, []int{1}); !errors.As(err, &le) || le.Field != "episode_chars" || le.Index != 1 {
		t.Fatalf("expected episode char limit, got %v", err)
	}
}
