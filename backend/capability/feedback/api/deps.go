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

// SubjectReader resolves the session subject's identity facts for one account.
// It is satisfied behind an assembly thin adapter over the identity
// capability; the feedback domain never imports identity. A nil port (before
// wiring) leaves the snapshot blank rather than failing submission.
type SubjectReader interface {
	Subject(ctx context.Context, userID string) (SubjectSnapshot, error)
}

// AttachmentLookup projects stored attachment metadata by resource id. Reserved
// for a later read-projection batch: the current surface lists the attachment
// count and opaque ids only. The future batch will inject this port; until
// then no Deps field carries it.
type AttachmentLookup interface {
	ByIDs(ctx context.Context, ids []string) (map[string]AttachmentMeta, error)
}

// Deps is the complete dependency statement of the capability. There is no
// option bag and no post-construction injection.
type Deps struct {
	Feedbacks FeedbackStore
	// Subjects supplies the submitter's identity snapshot. It may be nil until
	// the assembly adapter over identity is wired.
	Subjects SubjectReader
	// Now is injected so timestamps are deterministic in tests.
	Now func() time.Time
	// NewID mints the feedback identity (UUIDv7 in production).
	NewID func() (string, error)
}
