// Package internal owns the feedback submission rules: the field ceilings, the
// kind vocabulary and attachment-id normalization. It holds no port, no clock
// and no IO.
package internal

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/feedback/api"
)

const (
	// maxTitleLength bounds the one-line subject.
	maxTitleLength = 200
	// maxContentLength bounds the free-form body.
	maxContentLength = 20_000
	// maxAttachmentCount bounds one submission's attachment list.
	maxAttachmentCount = 9
	// maxAttachmentIDLength bounds one opaque resource id.
	maxAttachmentIDLength = 200
	// maxContactLength bounds the optional reachability note, measured in runes.
	maxContactLength = 200
)

// ValidateOwner rejects a submission whose owner was not resolved.
func ValidateOwner(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return invalid("the caller account is required")
	}
	return nil
}

// ValidateSubmit checks a submission payload before it reaches the store.
func ValidateSubmit(in api.SubmitFeedbackInput) error {
	title := strings.TrimSpace(in.Title)
	switch {
	case title == "":
		return invalid("title is required")
	case len(title) > maxTitleLength:
		return invalid("title is too long")
	}
	if len(in.Content) > maxContentLength {
		return invalid("content is too long")
	}
	attachments, err := NormalizeAttachments(in.AttachmentResourceIDs)
	if err != nil {
		return err
	}
	if len(attachments) > maxAttachmentCount {
		return invalid("too many attachments")
	}
	return nil
}

// NormalizeContact resolves the optional reachability note. A blank contact
// falls back to the snapshot email, then the snapshot username; the final
// value is bounded by the contact rune ceiling. Snapshot facts are trusted
// identity facts, so the ceiling guards the caller-supplied note and the
// resolved fallback alike.
func NormalizeContact(raw string, snap api.SubjectSnapshot) (string, error) {
	contact := strings.TrimSpace(raw)
	if contact == "" {
		contact = strings.TrimSpace(snap.UserEmail)
	}
	if contact == "" {
		contact = strings.TrimSpace(snap.UserName)
	}
	if utf8.RuneCountInString(contact) > maxContactLength {
		return "", invalid("contact is too long")
	}
	return contact, nil
}

// NormalizeKind maps an explicit kind onto the vocabulary. An empty kind is
// other; anything outside the vocabulary is refused instead of silently
// becoming other, so a typo stays visible to the submitter.
func NormalizeKind(kind string) (string, error) {
	kind = strings.TrimSpace(strings.ToLower(kind))
	if kind == "" {
		return api.KindOther, nil
	}
	switch kind {
	case api.KindBug, api.KindFeature, api.KindImprovement, api.KindOther:
		return kind, nil
	}
	return "", invalid("kind must be one of bug, feature, improvement, other")
}

// AttachmentKindAllowed reports whether the assets resource kind may be
// attached to a feedback submission. The admitted kinds are the feedback
// screenshot / short-clip set; the existence and ownership proof stays with the
// injected assets lookup port.
func AttachmentKindAllowed(kind string) bool {
	switch kind {
	case api.AttachmentKindImage, api.AttachmentKindVideo:
		return true
	}
	return false
}

// NormalizeAttachments trims the attachment ids, drops blanks and duplicates,
// and keeps the submitted order. It never mints, resolves or validates that a
// resource exists: the ids are opaque and existence stays with capability/assets.
func NormalizeAttachments(ids []string) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if len(id) > maxAttachmentIDLength {
			return nil, invalid("an attachment resource id is too long")
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	return cleaned, nil
}

// Invalid classifies a caller mistake on the submission axis.
func Invalid(format string, args ...any) error {
	return invalid(format, args...)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}
