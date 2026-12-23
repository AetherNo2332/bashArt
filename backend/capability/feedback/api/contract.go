// Package api is the only public surface of capability/feedback: user
// feedback submission and self-service listing, plus administrator triage,
// reply, archive and delete with optimistic revision control. It exports no
// entities, no store types and no functions.
package api

import (
	"context"
	"time"
)

// Feedback category vocabulary.
const (
	CategoryBug     = "bug"
	CategoryFeature = "feature"
	CategoryBilling = "billing"
	CategoryOther   = "other"
)

// Feedback lifecycle vocabulary.
const (
	StatusOpen       = "open"
	StatusInProgress = "in_progress"
	StatusResolved   = "resolved"
	StatusArchived   = "archived"
)

// Validation and pagination bounds shared across domain rules and HTTP parsing.
const (
	MinTitleRunes     = 1
	MaxTitleRunes     = 120
	MinContentRunes   = 1
	MaxContentRunes   = 4000
	MaxAdminReplyRune = 2000

	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Feedback is one user feedback item.
type Feedback struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Category   string     `json:"category"`
	Title      string     `json:"title"`
	Content    string     `json:"content"`
	Status     string     `json:"status"`
	AdminReply string     `json:"admin_reply"`
	RepliedBy  string     `json:"replied_by,omitempty"`
	RepliedAt  *time.Time `json:"replied_at,omitempty"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	Revision   int64      `json:"revision"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// SubmitRequest is the authenticated user's feedback submission payload.
type SubmitRequest struct {
	Category string `json:"category"`
	Title    string `json:"title"`
	Content  string `json:"content"`
}

// ListMineQuery pages and optionally filters the authenticated user's own items.
type ListMineQuery struct {
	Page     int
	PageSize int
	Status   string
}

// AdminListQuery pages and filters the administrator feedback inbox.
type AdminListQuery struct {
	Page     int
	PageSize int
	Status   string
	Category string
	UserID   string
	Keyword  string
}

// FeedbackPage is one paged list of feedback items.
type FeedbackPage struct {
	Items    []Feedback `json:"items"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

// AdminUpdateRequest is the administrator's partial triage/reply update.
// A nil pointer leaves that field unchanged. ExpectedRevision must match the
// stored revision; a stale value is rejected with ErrConflict.
type AdminUpdateRequest struct {
	Status           *string `json:"status,omitempty"`
	AdminReply       *string `json:"admin_reply,omitempty"`
	ExpectedRevision int64   `json:"expected_revision"`
}

// UserFeedback is the authenticated user's feedback axis.
type UserFeedback interface {
	Submit(ctx context.Context, actor string, req SubmitRequest) (Feedback, error)
	ListMine(ctx context.Context, userID string, query ListMineQuery) (FeedbackPage, error)
}

// AdminFeedback is the administrator's feedback triage axis.
type AdminFeedback interface {
	AdminList(ctx context.Context, query AdminListQuery) (FeedbackPage, error)
	AdminGet(ctx context.Context, id string) (Feedback, error)
	AdminUpdate(ctx context.Context, actor, id string, req AdminUpdateRequest) (Feedback, error)
	AdminArchive(ctx context.Context, actor, id string, expectedRevision int64) (Feedback, error)
	AdminDelete(ctx context.Context, actor, id string) error
}
