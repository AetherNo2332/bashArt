// Package internal owns the banner invariant rules: notice-type vocabulary,
// link shape, title-run validation and the valid display window. It holds no
// port, no clock and no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/outbound"
)

// maxRunTextLength bounds one title-run segment.
const maxRunTextLength = 200

// ValidateCreate checks a banner creation payload.
func ValidateCreate(in api.CreateBannerInput) error {
	if strings.TrimSpace(in.Title) == "" {
		return invalid("title is required")
	}
	if err := validateLink(in.Link); err != nil {
		return err
	}
	if err := validateRuns(in.TitleRuns); err != nil {
		return err
	}
	return ValidateWindowTimes(in.StartsAt, in.EndsAt)
}

// ValidateUpdate checks a partial banner update.
func ValidateUpdate(in api.UpdateBannerInput) error {
	if err := ValidateExpectedRevision(in.ExpectedRevision); err != nil {
		return err
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) == "" {
		return invalid("title must not be empty")
	}
	if in.Link != nil {
		if err := validateLink(*in.Link); err != nil {
			return err
		}
	}
	if in.TitleRuns != nil {
		if err := validateRuns(in.TitleRuns); err != nil {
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

// NormalizeNoticeType maps an explicit type onto the vocabulary; unknown
// values fall back to notice.
func NormalizeNoticeType(noticeType string) string {
	noticeType = strings.TrimSpace(strings.ToLower(noticeType))
	known := map[string]bool{
		api.NoticeNotice: true, api.NoticeActivity: true, api.NoticeUpdate: true, api.NoticeWarning: true,
	}
	if known[noticeType] {
		return noticeType
	}
	return api.NoticeNotice
}

// NormalizeStatus maps an explicit status onto the vocabulary; unknown values
// fall back to inactive.
func NormalizeStatus(status string) string {
	status = strings.TrimSpace(strings.ToLower(status))
	known := map[string]bool{
		api.BannerActive: true, api.BannerInactive: true,
	}
	if known[status] {
		return status
	}
	return api.BannerInactive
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
	if len(runs) == 0 {
		return nil
	}
	for _, run := range runs {
		if len(run.Text) > maxRunTextLength {
			return invalid("title run text is too long")
		}
		if run.FontSize < 0 {
			return invalid("title run font size must be non-negative")
		}
	}
	return nil
}
