package prompt

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestCheckPromptAfterReferenceHeader(t *testing.T) {
	header := "[refs:角色A,场景B]\n"
	body := strings.Repeat("字", 300)
	full := header + body
	v, err := Check(full, header, 1000, 0)
	if err != nil || v.Status != StatusOK || v.EffectiveChars != 300 {
		t.Fatalf("300 chars after header must pass: %+v %v", v, err)
	}
	short := header + strings.Repeat("字", 299)
	v, err = Check(short, header, 1000, 0)
	if !errors.Is(err, api.ErrPromptTooShort) || v.Status != StatusTooShort || v.EffectiveChars != 299 {
		t.Fatalf("299 effective chars must be rejected: %+v %v", v, err)
	}
	// Without the header as a prefix nothing is subtracted.
	v, err = Check(strings.Repeat("字", 300), header, 1000, 0)
	if err != nil || v.EffectiveChars != 300 {
		t.Fatalf("unprefixed header must not be subtracted: %+v %v", v, err)
	}
}

func TestCheckPromptCondenseBudget(t *testing.T) {
	full := strings.Repeat("字", 1201)
	v, err := Check(full, "", 1000, 0)
	if !errors.Is(err, api.ErrCondenseRequired) || v.Status != StatusNeedsCondense {
		t.Fatalf("first overrun needs condensing: %+v %v", v, err)
	}
	v, err = Check(full, "", 1000, 1)
	if !errors.Is(err, api.ErrCondenseRequired) || v.Status != StatusNeedsCondense {
		t.Fatalf("second overrun still needs one more condense: %+v %v", v, err)
	}
	v, err = Check(full, "", 1000, 2)
	if !errors.Is(err, api.ErrPromptTooLong) || v.Status != StatusTooLong {
		t.Fatalf("overlong prompt after two condense passes must be rejected: %+v %v", v, err)
	}
	if _, err := Check(full, "", 1000, 3); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("more than two attempts is invalid, got %v", err)
	}
	if _, err := Check(strings.Repeat("字", 300), "", 1000, 0); err != nil {
		t.Fatalf("prompt within max must pass: %v", err)
	}
}

func TestSegmentReferenceAndShotBounds(t *testing.T) {
	if err := ValidateSegmentSeconds(4); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSegmentSeconds(60); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSegmentSeconds(3); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("3s segment must be invalid, got %v", err)
	}
	if err := ValidateSegmentSeconds(61); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("61s segment must be invalid, got %v", err)
	}
	var le *api.LimitError
	if err := ValidateShotDuration(61); !errors.As(err, &le) || le.Field != "shot_seconds" || le.Limit != 60 {
		t.Fatalf("shot over 60s must carry limit, got %v", err)
	}
	if err := ValidateReferenceCount(20); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReferenceCount(21); !errors.As(err, &le) || le.Field != "reference_images" || le.Limit != 20 {
		t.Fatalf("21 references must be rejected, got %v", err)
	}
}
