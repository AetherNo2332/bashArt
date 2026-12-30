// Package internal owns the banner invariant rules: notice-type / status
// vocabulary, link shape, title-run whitelist validation and the valid display
// window. It holds no port, no clock and no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/outbound"
)

// ValidateCreate checks a banner creation payload.
func ValidateCreate(in api.CreateBannerInput) error {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return invalid("title is required")
	}
	if utf8.RuneCountInString(title) > api.MaxTitleRunes {
		return invalid("title is too long")
	}
	if err := validateRuns(in.TitleRuns); err != nil {
		return err
	}
	if err := validateLink(in.Link); err != nil {
		return err
	}
	if _, err := ValidateNoticeType(in.NoticeType); err != nil {
		return err
	}
	if _, err := ValidateStatus(in.Status); err != nil {
		return err
	}
	return ValidateWindowTimes(in.StartsAt, in.EndsAt)
}

// ValidateUpdate checks a partial banner update.
func ValidateUpdate(in api.UpdateBannerInput) error {
	if err := ValidateExpectedRevision(in.ExpectedRevision); err != nil {
		return err
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return invalid("title must not be empty")
		}
		if utf8.RuneCountInString(title) > api.MaxTitleRunes {
			return invalid("title is too long")
		}
	}
	if in.TitleRuns != nil {
		if err := validateRuns(in.TitleRuns); err != nil {
			return err
		}
	}
	if in.Link != nil {
		if err := validateLink(*in.Link); err != nil {
			return err
		}
	}
	if in.NoticeType != nil {
		if _, err := ValidateNoticeType(*in.NoticeType); err != nil {
			return err
		}
	}
	if in.Status != nil {
		if _, err := ValidateStatus(*in.Status); err != nil {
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

// ValidateNoticeType maps an explicit type onto the vocabulary. An empty input
// keeps the notice default; any other unknown value fails closed instead of
// silently falling back.
func ValidateNoticeType(noticeType string) (string, error) {
	noticeType = strings.TrimSpace(strings.ToLower(noticeType))
	if noticeType == "" {
		return api.NoticeNotice, nil
	}
	switch noticeType {
	case api.NoticeNotice, api.NoticeActivity, api.NoticeUpdate, api.NoticeWarning:
		return noticeType, nil
	}
	return "", invalid("unknown banner notice type")
}

// ValidateStatus maps an explicit status onto the vocabulary. An empty input
// keeps the inactive default; any other unknown value fails closed instead of
// silently falling back.
func ValidateStatus(status string) (string, error) {
	status = strings.TrimSpace(strings.ToLower(status))
	if status == "" {
		return api.BannerInactive, nil
	}
	switch status {
	case api.BannerActive, api.BannerInactive:
		return status, nil
	}
	return "", invalid("unknown banner status")
}

// ValidateWindowTimes rejects an end time at or before the start time.
func ValidateWindowTimes(startsAt, endsAt *time.Time) error {
	if startsAt == nil || endsAt == nil {
		return nil
	}
	if endsAt.Before(*startsAt) {
		return invalid("banner ends at before it starts")
	}
	return nil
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

func validateLink(link string) error {
	link = strings.TrimSpace(link)
	if link == "" {
		return nil
	}
	if utf8.RuneCountInString(link) > api.MaxBannerLinkRunes {
		return invalid("link is too long")
	}
	if strings.HasPrefix(link, "/") {
		return nil
	}
	// Shape validation only: CheckURL parses and rejects credentials / schemes /
	// private literals without dialing; the banner link is rendered by the
	// client, not fetched by the server.
	if _, err := outbound.CheckURL(link, outbound.Policy{AllowInsecure: true, AllowPrivate: true}); err != nil {
		return invalid("link must be a local path or an http(s) URL")
	}
	return nil
}

func validateRuns(runs []api.BannerTitleRun) error {
	if len(runs) > api.MaxBannerTitleRuns {
		return invalid("too many title runs")
	}
	total := 0
	for i, run := range runs {
		if run.FontWeight != "" && !isValidWeight(run.FontWeight) {
			return invalid("title run %d: unknown font weight", i)
		}
		if run.FontFamily != "" && !isValidFamily(run.FontFamily) {
			return invalid("title run %d: unknown font family", i)
		}
		if run.Color != "" && !isValidColor(run.Color) {
			return invalid("title run %d: color must be #RGB or #RRGGBB", i)
		}
		if run.FontSize != 0 && (run.FontSize < api.BannerFontSizeMin || run.FontSize > api.BannerFontSizeMax) {
			return invalid("title run %d: font size must be between %d and %d", i, api.BannerFontSizeMin, api.BannerFontSizeMax)
		}
		total += utf8.RuneCountInString(run.Text)
	}
	if total > api.MaxTitleRunes {
		return invalid("styled title is too long")
	}
	return nil
}

func isValidWeight(weight string) bool {
	switch weight {
	case api.BannerWeightNormal, api.BannerWeightMedium, api.BannerWeightSemiBold, api.BannerWeightBold:
		return true
	}
	return false
}

func isValidFamily(family string) bool {
	switch family {
	case api.BannerFamilySans, api.BannerFamilySerif, api.BannerFamilyMono:
		return true
	}
	return false
}

// isValidColor accepts #RGB and #RRGGBB hex strings.
func isValidColor(color string) bool {
	if len(color) != 4 && len(color) != 7 {
		return false
	}
	if color[0] != '#' {
		return false
	}
	for _, r := range color[1:] {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
