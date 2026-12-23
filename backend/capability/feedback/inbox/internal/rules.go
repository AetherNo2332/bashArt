// Package internal owns the pure feedback inbox invariants: input validation,
// status transition rules, pagination clamping and domain error helpers. It
// holds no port, no clock and no IO.
package internal

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/feedback/api"
)

// ValidateSubmit validates and normalizes a user feedback submission.
func ValidateSubmit(req api.SubmitRequest) (category, title, content string, err error) {
	category = normalizeEnum(req.Category)
	if !isValidCategory(category) {
		return "", "", "", Invalid("category must be one of bug, feature, billing, other")
	}
	title = strings.TrimSpace(req.Title)
	titleRunes := utf8.RuneCountInString(title)
	if titleRunes < api.MinTitleRunes || titleRunes > api.MaxTitleRunes {
		return "", "", "", Invalid("title length must be between %d and %d characters", api.MinTitleRunes, api.MaxTitleRunes)
	}
	content = strings.TrimSpace(req.Content)
	contentRunes := utf8.RuneCountInString(content)
	if contentRunes < api.MinContentRunes || contentRunes > api.MaxContentRunes {
		return "", "", "", Invalid("content length must be between %d and %d characters", api.MinContentRunes, api.MaxContentRunes)
	}
	return category, title, content, nil
}

// ValidateAdminUpdate validates and normalizes an administrator partial update.
func ValidateAdminUpdate(req api.AdminUpdateRequest) (status, reply *string, err error) {
	if err := ValidateExpectedRevision(req.ExpectedRevision); err != nil {
		return nil, nil, err
	}
	if req.Status == nil && req.AdminReply == nil {
		return nil, nil, Invalid("at least one of status or admin_reply is required")
	}
	if req.Status != nil {
		norm := normalizeEnum(*req.Status)
		if !isValidStatus(norm) {
			return nil, nil, Invalid("status must be one of open, in_progress, resolved, archived")
		}
		status = &norm
	}
	if req.AdminReply != nil {
		trimmed := strings.TrimSpace(*req.AdminReply)
		if utf8.RuneCountInString(trimmed) > api.MaxAdminReplyRune {
			return nil, nil, Invalid("admin_reply length must be at most %d characters", api.MaxAdminReplyRune)
		}
		reply = &trimmed
	}
	return status, reply, nil
}

// ValidateTransition enforces the feedback status state machine. Archived rows
// are terminal and cannot be modified through AdminUpdate.
func ValidateTransition(from, to string) error {
	if from == api.StatusArchived {
		return Conflict("archived feedback cannot be modified")
	}
	if from == to {
		return nil
	}
	switch from {
	case api.StatusOpen:
		if to == api.StatusInProgress || to == api.StatusResolved || to == api.StatusArchived {
			return nil
		}
	case api.StatusInProgress:
		if to == api.StatusOpen || to == api.StatusResolved || to == api.StatusArchived {
			return nil
		}
	case api.StatusResolved:
		if to == api.StatusInProgress || to == api.StatusArchived {
			return nil
		}
	}
	return Conflict("status transition from %q to %q is not allowed", from, to)
}

// ValidateExpectedRevision rejects missing or non-positive CAS revisions.
func ValidateExpectedRevision(expectedRevision int64) error {
	if expectedRevision < 1 {
		return Invalid("expected_revision must be a positive integer")
	}
	return nil
}

// ValidateStatusFilter normalizes an optional status filter.
func ValidateStatusFilter(raw string) (string, error) {
	status := normalizeEnum(raw)
	if status == "" {
		return "", nil
	}
	if !isValidStatus(status) {
		return "", Invalid("status filter must be one of open, in_progress, resolved, archived")
	}
	return status, nil
}

// ValidateCategoryFilter normalizes an optional category filter.
func ValidateCategoryFilter(raw string) (string, error) {
	category := normalizeEnum(raw)
	if category == "" {
		return "", nil
	}
	if !isValidCategory(category) {
		return "", Invalid("category filter must be one of bug, feature, billing, other")
	}
	return category, nil
}

// NormalizePagination clamps page to >= 1 and pageSize to [1, MaxPageSize].
func NormalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}
	if pageSize > api.MaxPageSize {
		pageSize = api.MaxPageSize
	}
	return page, pageSize
}

func normalizeEnum(raw string) string {
	return strings.TrimSpace(strings.ToLower(raw))
}

func isValidCategory(category string) bool {
	switch category {
	case api.CategoryBug, api.CategoryFeature, api.CategoryBilling, api.CategoryOther:
		return true
	}
	return false
}

func isValidStatus(status string) bool {
	switch status {
	case api.StatusOpen, api.StatusInProgress, api.StatusResolved, api.StatusArchived:
		return true
	}
	return false
}

// Invalid wraps a validation failure under api.ErrInvalid.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalid, fmt.Sprintf(format, args...))
}

// Conflict wraps a revision or lifecycle conflict under api.ErrConflict.
func Conflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrConflict, fmt.Sprintf(format, args...))
}
