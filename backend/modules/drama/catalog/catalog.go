// axis: drama.catalog | root: none

// Package catalog owns the Drama catalog invariants: work settings, chapter
// import bounds, chapter selection and automatic episode splitting. Every rule
// is a pure function; persistence and authorization stay in the domain root.
package catalog

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"bashart/backend/modules/drama/api"
)

// RuneCount is the one text-length measure used by all Drama limits.
func RuneCount(s string) int { return utf8.RuneCountInString(s) }

// DefaultSettings fills every omitted setting with the documented default.
func DefaultSettings(s api.WorkSettings) api.WorkSettings {
	if strings.TrimSpace(s.AspectRatio) == "" {
		s.AspectRatio = "9:16"
	}
	if strings.TrimSpace(s.Language) == "" {
		s.Language = "zh-CN"
	}
	if strings.TrimSpace(s.Mode) == "" {
		s.Mode = api.ModeEpisodeConfirm
	}
	if s.Concurrency == 0 {
		s.Concurrency = api.DefaultConcurrency
	}
	if s.PromptMaxChars == 0 {
		s.PromptMaxChars = api.DefaultPromptMax
	}
	return s
}

// ValidateSettings normalizes and validates the work settings. It returns the
// normalized settings so callers persist the defaults that were applied.
func ValidateSettings(s api.WorkSettings) (api.WorkSettings, error) {
	s = DefaultSettings(s)
	if err := ValidateTitle(s.Title); err != nil {
		return api.WorkSettings{}, err
	}
	if !validAspectRatio(s.AspectRatio) {
		return api.WorkSettings{}, fmt.Errorf("%w: aspect_ratio must look like 9:16", api.ErrInvalid)
	}
	if n := RuneCount(strings.TrimSpace(s.Language)); n < 2 || n > 16 {
		return api.WorkSettings{}, fmt.Errorf("%w: language must be 2..16 characters", api.ErrInvalid)
	}
	switch s.Mode {
	case api.ModeSampleConfirm, api.ModeEpisodeConfirm, api.ModeAuto:
	default:
		return api.WorkSettings{}, fmt.Errorf("%w: unknown production mode %q", api.ErrInvalid, s.Mode)
	}
	if s.Concurrency < api.MinConcurrency || s.Concurrency > api.MaxConcurrency {
		return api.WorkSettings{}, &api.LimitError{Field: "concurrency", Limit: api.MaxConcurrency, Actual: s.Concurrency}
	}
	if s.PromptMaxChars < api.MinPromptChars || s.PromptMaxChars > api.MaxPromptMax {
		return api.WorkSettings{}, &api.LimitError{Field: "prompt_max_chars", Limit: api.MaxPromptMax, Actual: s.PromptMaxChars}
	}
	return s, nil
}

// ValidateTitle enforces the 80-character work/name bound.
func ValidateTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("%w: title is required", api.ErrInvalid)
	}
	if n := RuneCount(title); n > api.MaxNameChars {
		return &api.LimitError{Field: "name", Limit: api.MaxNameChars, Actual: n}
	}
	return nil
}

func validAspectRatio(s string) bool {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 2 {
			return false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 {
			return false
		}
	}
	return true
}

// ValidateChapterInputs applies the import bounds: 1..3000 chapters, each at
// most 60,000 characters, the whole book at most 6,000,000 characters, and
// names of at most 80 characters. Errors carry the field and 1-based chapter
// position of the first violation.
func ValidateChapterInputs(chapters []api.ChapterInput) (int, error) {
	if len(chapters) < api.MinChapters {
		return 0, fmt.Errorf("%w: at least %d chapter is required", api.ErrInvalid, api.MinChapters)
	}
	if len(chapters) > api.MaxChapters {
		return 0, &api.LimitError{Field: "chapters", Limit: api.MaxChapters, Actual: len(chapters)}
	}
	total := 0
	for i, ch := range chapters {
		idx := i + 1
		if strings.TrimSpace(ch.Content) == "" {
			return 0, fmt.Errorf("%w: chapter %d content is empty", api.ErrInvalid, idx)
		}
		if n := RuneCount(ch.Title); n > api.MaxNameChars {
			return 0, &api.LimitError{Field: "chapter_name", Index: idx, Limit: api.MaxNameChars, Actual: n}
		}
		n := RuneCount(ch.Content)
		if n > api.MaxChapterChars {
			return 0, &api.LimitError{Field: "chapter_chars", Index: idx, Limit: api.MaxChapterChars, Actual: n}
		}
		total += n
		if total > api.MaxBookChars {
			return 0, &api.LimitError{Field: "book_chars", Index: idx, Limit: api.MaxBookChars, Actual: total}
		}
	}
	return total, nil
}

// NormalizePerEpisode applies the automatic split default (12 chapters per
// episode when omitted) and enforces the 1..12 range.
func NormalizePerEpisode(n int) (int, error) {
	if n == 0 {
		return api.MaxEpisodeChapters, nil
	}
	if n < 1 || n > api.MaxEpisodeChapters {
		return 0, &api.LimitError{Field: "episode_chapters", Limit: api.MaxEpisodeChapters, Actual: n}
	}
	return n, nil
}

// AutoSplit groups the ordered chapters into consecutive episodes. Each episode
// holds at most perEpisode chapters and at most 40,000 characters; a chapter
// that alone exceeds the episode character bound is reported at its index.
func AutoSplit(chapters []api.Chapter, perEpisode int) ([][]int, error) {
	per, err := NormalizePerEpisode(perEpisode)
	if err != nil {
		return nil, err
	}
	if len(chapters) < api.MinChapters {
		return nil, fmt.Errorf("%w: at least one chapter is required", api.ErrInvalid)
	}
	if len(chapters) > api.MaxChapters {
		return nil, &api.LimitError{Field: "chapters", Limit: api.MaxChapters, Actual: len(chapters)}
	}
	groups := [][]int{}
	cur := []int{}
	curChars := 0
	for _, ch := range chapters {
		n := RuneCount(ch.Content)
		if n > api.MaxEpisodeChars {
			return nil, &api.LimitError{Field: "episode_chars", Index: ch.Index, Limit: api.MaxEpisodeChars, Actual: n}
		}
		if len(cur) > 0 && (len(cur) >= per || curChars+n > api.MaxEpisodeChars) {
			groups = append(groups, cur)
			cur = []int{}
			curChars = 0
		}
		cur = append(cur, ch.Index)
		curChars += n
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups, nil
}

// ValidateEpisodeSelection checks a manual chapter selection: strictly
// increasing chapter indexes of the same work, 1..12 chapters and at most
// 40,000 characters in total. It returns the selected character count.
func ValidateEpisodeSelection(chapters []api.Chapter, indexes []int) (int, error) {
	if len(indexes) == 0 {
		return 0, fmt.Errorf("%w: an episode needs at least one chapter", api.ErrInvalid)
	}
	if len(indexes) > api.MaxEpisodeChapters {
		return 0, &api.LimitError{Field: "episode_chapters", Limit: api.MaxEpisodeChapters, Actual: len(indexes)}
	}
	byIndex := map[int]api.Chapter{}
	for _, ch := range chapters {
		byIndex[ch.Index] = ch
	}
	total := 0
	prev := 0
	for _, idx := range indexes {
		if idx <= prev {
			return 0, fmt.Errorf("%w: chapter indexes must be strictly increasing and unique", api.ErrInvalid)
		}
		prev = idx
		ch, ok := byIndex[idx]
		if !ok {
			return 0, fmt.Errorf("%w: chapter %d does not belong to this work", api.ErrInvalid, idx)
		}
		total += RuneCount(ch.Content)
		if total > api.MaxEpisodeChars {
			return 0, &api.LimitError{Field: "episode_chars", Index: idx, Limit: api.MaxEpisodeChars, Actual: total}
		}
	}
	return total, nil
}

// ValidateEpisodeTitle allows an omitted title (the domain fills a default) but
// bounds an explicit title to 80 characters.
func ValidateEpisodeTitle(title string) error {
	if n := RuneCount(title); n > api.MaxNameChars {
		return &api.LimitError{Field: "episode_name", Limit: api.MaxNameChars, Actual: n}
	}
	return nil
}
