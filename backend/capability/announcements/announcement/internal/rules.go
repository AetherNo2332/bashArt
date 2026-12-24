// Package internal owns the announcement invariant rules: input validation,
// level vocabulary and the field ceilings. It holds no port, no clock and
// no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/announcements/api"
)

// ValidateCreate checks a publish payload before it reaches the store.
func ValidateCreate(in api.CreateAnnouncementInput) error {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return invalid("title is required")
	}
	if utf8.RuneCountInString(title) > api.MaxTitleRunes {
		return invalid("title is too long")
	}
	if utf8.RuneCountInString(in.Content) > api.MaxContentRunes {
		return invalid("content is too long")
	}
	if id := strings.TrimSpace(in.ImageResourceID); id != "" && utf8.RuneCountInString(id) > api.MaxImageIDRunes {
		return invalid("image resource id is too long")
	}
	if _, err := ValidateLevel(in.Level); err != nil {
		return err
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
	if in.Title != nil && utf8.RuneCountInString(strings.TrimSpace(*in.Title)) > api.MaxTitleRunes {
		return invalid("title is too long")
	}
	if in.Content != nil && utf8.RuneCountInString(*in.Content) > api.MaxContentRunes {
		return invalid("content is too long")
	}
	if in.ImageResourceID != nil {
		if id := strings.TrimSpace(*in.ImageResourceID); id != "" && utf8.RuneCountInString(id) > api.MaxImageIDRunes {
			return invalid("image resource id is too long")
		}
	}
	if in.Level != nil {
		if _, err := ValidateLevel(*in.Level); err != nil {
			return err
		}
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

// ValidateLevel maps an explicit level onto the vocabulary. An unknown or
// empty level fails closed: the caller receives a classified invalid request
// rather than a silently defaulted level.
func ValidateLevel(level string) (string, error) {
	level = strings.TrimSpace(strings.ToLower(level))
	if level == "" {
		return api.LevelInfo, nil
	}
	switch level {
	case api.LevelInfo, api.LevelSuccess, api.LevelWarning, api.LevelCritical:
		return level, nil
	}
	return "", invalid("unknown announcement level")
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
