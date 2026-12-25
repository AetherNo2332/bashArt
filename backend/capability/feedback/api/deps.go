// axis: none

package api

import (
	"context"
	"time"
)

// FeedbackStore is the feedback persistence seam implemented by
// capability/feedback/store and injected by assembly/. The domain never imports
// its own adapter.
type FeedbackStore interface {
	// Create inserts one row and returns it as stored.
	Create(ctx context.Context, feedback Feedback) (Feedback, error)
	// Get reads one row. ok=false means no row exists.
	Get(ctx context.Context, id string) (Feedback, bool, error)
	// PageByUser pages one owner's rows, newest first.
	PageByUser(ctx context.Context, userID string, page, pageSize int) ([]Feedback, int64, error)
	// Page pages every row matching the administrator filter, newest first.
	Page(ctx context.Context, query AdminFeedbackQuery) ([]Feedback, int64, error)
	// UpdateHandling overwrites the mutable triage fields of one row and returns
	// the stored row. A missing row is ErrNotFound.
	UpdateHandling(ctx context.Context, update HandlingUpdate) (Feedback, error)
	// Delete hard-deletes one row. A missing row is ErrNotFound.
	Delete(ctx context.Context, id string) error
	// ResourceReferenced reports whether any row still names the resource id as
	// an attachment. Read errors are returned so deletion fails closed.
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}

// Deps is the complete dependency statement of the capability. There is no
// option bag and no post-construction injection.
type Deps struct {
	Feedbacks FeedbackStore
	// Now is injected so timestamps are deterministic in tests.
	Now func() time.Time
	// NewID mints the feedback identity (UUIDv7 in production).
	NewID func() (string, error)
}
