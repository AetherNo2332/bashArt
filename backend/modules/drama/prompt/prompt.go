// axis: drama.prompt | root: Verdict

// Package prompt owns the D07 prompt and media-segment bounds: a video prompt
// must still carry at least 300 characters after the reference-image header,
// an over-long prompt may be condensed at most twice, and a segment lasts
// 4..60 seconds with at most 20 reference images.
package prompt

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"bashart/backend/modules/drama/api"
)

// Verdict is the classification of one prompt against its limits.
type Verdict struct {
	EffectiveChars int    `json:"effective_chars"`
	MaxChars       int    `json:"max_chars"`
	Status         string `json:"status"`
}

const (
	StatusOK            = "ok"
	StatusTooShort      = "too_short"
	StatusNeedsCondense = "needs_condense"
	StatusTooLong       = "too_long"
)

// EffectiveChars counts the prompt after subtracting the reference header when
// the header is actually a prefix of the full prompt.
func EffectiveChars(full, refHeader string) int {
	n := utf8.RuneCountInString(full)
	if refHeader != "" && strings.HasPrefix(full, refHeader) {
		n -= utf8.RuneCountInString(refHeader)
	}
	return n
}

// Check classifies a prompt. maxChars <= 0 uses the default; attempts is the
// number of condense passes already used (0..2). On a non-ok verdict the error
// is ErrPromptTooShort, ErrCondenseRequired or ErrPromptTooLong.
func Check(full, refHeader string, maxChars, attempts int) (Verdict, error) {
	if attempts < 0 || attempts > api.MaxCondenseAttempts {
		return Verdict{}, fmt.Errorf("%w: condense attempts %d must be 0..%d", api.ErrInvalid, attempts, api.MaxCondenseAttempts)
	}
	if maxChars <= 0 {
		maxChars = api.DefaultPromptMax
	}
	if maxChars < api.MinPromptChars {
		return Verdict{}, fmt.Errorf("%w: max prompt chars %d is below the minimum %d", api.ErrInvalid, maxChars, api.MinPromptChars)
	}
	eff := EffectiveChars(full, refHeader)
	v := Verdict{EffectiveChars: eff, MaxChars: maxChars}
	if eff < api.MinPromptChars {
		v.Status = StatusTooShort
		return v, fmt.Errorf("%w: %d characters after the reference header, minimum is %d", api.ErrPromptTooShort, eff, api.MinPromptChars)
	}
	if eff <= maxChars {
		v.Status = StatusOK
		return v, nil
	}
	if attempts >= api.MaxCondenseAttempts {
		v.Status = StatusTooLong
		return v, fmt.Errorf("%w: %d characters after the reference header, maximum is %d, condense attempts used %d", api.ErrPromptTooLong, eff, maxChars, attempts)
	}
	v.Status = StatusNeedsCondense
	return v, fmt.Errorf("%w: %d characters after the reference header, maximum is %d, attempt %d of %d", api.ErrCondenseRequired, eff, maxChars, attempts+1, api.MaxCondenseAttempts)
}

// ValidateSegmentSeconds enforces the 4..60 second segment range.
func ValidateSegmentSeconds(seconds int) error {
	if seconds < api.MinSegmentSeconds || seconds > api.MaxSegmentSeconds {
		return fmt.Errorf("%w: segment duration %ds must be %d..%ds", api.ErrInvalid, seconds, api.MinSegmentSeconds, api.MaxSegmentSeconds)
	}
	return nil
}

// ValidateShotDuration enforces the single-shot upper bound (and the segment
// lower bound because one shot is one generated segment).
func ValidateShotDuration(seconds int) error {
	if seconds > api.MaxShotSeconds {
		return &api.LimitError{Field: "shot_seconds", Limit: api.MaxShotSeconds, Actual: seconds}
	}
	return ValidateSegmentSeconds(seconds)
}

// ValidateReferenceCount enforces the reference-image cap of 20.
func ValidateReferenceCount(n int) error {
	if n < 0 {
		return fmt.Errorf("%w: negative reference count", api.ErrInvalid)
	}
	if n > api.MaxReferenceImages {
		return &api.LimitError{Field: "reference_images", Limit: api.MaxReferenceImages, Actual: n}
	}
	return nil
}
