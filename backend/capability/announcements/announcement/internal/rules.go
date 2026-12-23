// Package internal owns the announcement invariant rules: input validation,
// level normalization and the field ceilings. It holds no port, no clock and
// no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/announcements/api"
)

// maxTextLength bounds a title or content field.
const maxTextLength = 10_000

// ValidateCreate checks a publish payload before it reaches the store.
func ValidateCreate(in api.CreateAnnouncementInput) error {
	if strings.TrimSpace(in.Title) == "" {
		return invalid("title is required")
	}
	if len(in.Content) > maxTextLength {
		return invalid("content is too long")
	}
	if strings.TrimSpace(in.ImageResourceID) != "" && len(in.ImageResourceID) > 200 {
		return invalid("image resource id is too long")
	}
	return nil
}

// ValidateUpdate checks a partial update; nil pointers leave a field untouched.
func ValidateUpdate(in api.UpdateAnnouncementInput) error {
	if err := ValidateExpectedRevision(in.ExpectedRevision); err != nil {
		return err
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) == "" {
		return invalid("title must not be empty")
	}
	if in.Content != nil && len(*in.Content) > maxTextLength {
		return invalid("content is too long")
	}
	if in.ImageResourceID != nil && len(*in.ImageResourceID) > 200 {
		return invalid("image resource id is too long")
	}
	return nil
}

// ValidateExpectedRevision rejects a missing or non-positive expected revision.
// CAS writes always carry the revision the administrator read.
func ValidateExpectedRevision(expectedRevision int64) error {
	if expectedRevision < 1 {
		return invalid("expected_revision must be a positive integer")
	}
	return nil
}

// NormalizeLevel maps an explicit level onto the vocabulary; anything unknown
// falls back to info.
func NormalizeLevel(level string) string {
	level = strings.TrimSpace(strings.ToLower(level))
	known := map[string]bool{
		api.LevelInfo: true, api.LevelSuccess: true, api.LevelWarning: true, api.LevelCritical: true,
	}
	if known[level] {
		return level
	}
	return api.LevelInfo
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return invalid(format, args...)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// IsInvalid reports whether the error is the invalid-request sentinel.
func IsInvalid(err error) bool { return errors.Is(err, api.ErrInvalidRequest) }
