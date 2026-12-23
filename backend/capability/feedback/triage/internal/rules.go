// Package internal owns the administrator triage rules: actor / id validation,
// the status vocabulary, the note ceiling and the listing filter. It holds no
// port, no clock and no IO.
package internal

import (
	"fmt"
	"strings"

	"bashart/backend/capability/feedback/api"
)

// maxAdminNoteLength bounds one administrator note.
const maxAdminNoteLength = 2000

// maxReplyLength bounds one user-visible administrator reply. It matches the
// internal note ceiling: both are prose the administrator writes by hand.
const maxReplyLength = 2000

// ValidateActor rejects a triage write whose administrator was not resolved.
func ValidateActor(actor string) error {
	if strings.TrimSpace(actor) == "" {
		return invalid("the administrator account is required")
	}
	return nil
}

// ValidateID rejects a blank feedback id before the store is asked.
func ValidateID(id string) error {
	if strings.TrimSpace(id) == "" {
		return invalid("a feedback id is required")
	}
	return nil
}

// NormalizeStatus requires an explicit status from the triage vocabulary. It
// never falls back to a default: a triage write always states its decision.
func NormalizeStatus(status string) (string, error) {
	status = strings.TrimSpace(strings.ToLower(status))
	switch status {
	case api.StatusPending, api.StatusProcessing, api.StatusResolved, api.StatusClosed:
		return status, nil
	}
	return "", invalid("status must be one of pending, processing, resolved, closed")
}

// ValidateNote bounds the optional administrator note. A nil note leaves the
// stored note unchanged.
func ValidateNote(note *string) error {
	if note == nil {
		return nil
	}
	if len(strings.TrimSpace(*note)) > maxAdminNoteLength {
		return invalid("admin_note is too long")
	}
	return nil
}

// ValidateReply bounds the optional user-visible administrator reply. A nil
// reply leaves the stored answer unchanged; an empty one clears it.
func ValidateReply(reply *string) error {
	if reply == nil {
		return nil
	}
	if len(strings.TrimSpace(*reply)) > maxReplyLength {
		return invalid("reply is too long")
	}
	return nil
}

// NormalizeFilters validates the optional administrator listing filters. An
// empty filter matches every row; a value outside the vocabulary is refused
// instead of silently returning an empty page.
func NormalizeFilters(status, kind string) (string, string, error) {
	status = strings.TrimSpace(strings.ToLower(status))
	if status != "" {
		if _, err := NormalizeStatus(status); err != nil {
			return "", "", err
		}
	}
	kind = strings.TrimSpace(strings.ToLower(kind))
	switch kind {
	case "", api.KindBug, api.KindFeature, api.KindImprovement, api.KindOther:
	default:
		return "", "", invalid("kind must be one of bug, feature, improvement, other")
	}
	return status, kind, nil
}

// Invalid classifies a caller mistake on the triage axis.
func Invalid(format string, args ...any) error {
	return invalid(format, args...)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}
