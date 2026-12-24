// axis: feedback.intake | root: T

// Package intake enforces the user submission invariant: validate the resolved
// owner and the payload, mint the identity, stamp the initial pending state and
// page the caller's own rows. It holds no persistence of its own; the feedback
// store port is injected by the capability root.
package intake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/capability/feedback/intake/internal"
)

// store is the submission subpackage's own narrow persistence port.
type store interface {
	Create(ctx context.Context, feedback api.Feedback) (api.Feedback, error)
	PageByUser(ctx context.Context, userID string, page, pageSize int) ([]api.Feedback, int64, error)
}

// subjectReader is the submission subpackage's own narrow identity-snapshot
// port. It may be nil: before the assembly adapter is wired the snapshot is
// left blank rather than failing submission.
type subjectReader interface {
	Subject(ctx context.Context, userID string) (api.SubjectSnapshot, error)
}

// Deps is the submission invariant's dependency statement.
type Deps struct {
	Store    store
	Subjects subjectReader
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the submission facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	store    store
	subjects subjectReader
	now      func() time.Time
	newID    func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("feedback/intake: Deps.Store is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, internal.Invalid("feedback/intake: Deps.Now and Deps.NewID are required")
	}
	return &T{store: deps.Store, subjects: deps.Subjects, now: deps.Now, newID: deps.NewID}, nil
}

// Submit records one feedback item for the resolved owner. The owner is the
// caller the surface resolved from the session; it is never read from the
// payload, so a submitter cannot write into another account.
func (t *T) Submit(ctx context.Context, userID string, in api.SubmitFeedbackInput) (api.Feedback, error) {
	if err := internal.ValidateOwner(userID); err != nil {
		return api.Feedback{}, err
	}
	if err := internal.ValidateSubmit(in); err != nil {
		return api.Feedback{}, err
	}
	kind, err := internal.NormalizeKind(in.Kind)
	if err != nil {
		return api.Feedback{}, err
	}
	attachments, err := internal.NormalizeAttachments(in.AttachmentResourceIDs)
	if err != nil {
		return api.Feedback{}, err
	}
	snapshot, err := t.resolveSnapshot(ctx, userID)
	if err != nil {
		return api.Feedback{}, err
	}
	contact, err := internal.NormalizeContact(in.Contact, snapshot)
	if err != nil {
		return api.Feedback{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.Feedback{}, fmt.Errorf("%w: cannot mint feedback id", api.ErrStoreUnavailable)
	}
	now := t.now().UTC()
	feedback := api.Feedback{
		ID:                    id,
		UserID:                userID,
		UserName:              strings.TrimSpace(snapshot.UserName),
		UserEmail:             strings.TrimSpace(snapshot.UserEmail),
		Title:                 strings.TrimSpace(in.Title),
		Content:               in.Content,
		Contact:               contact,
		Kind:                  kind,
		Status:                api.StatusPending,
		AttachmentResourceIDs: attachments,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	created, err := t.store.Create(ctx, feedback)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	return created, nil
}

// resolveSnapshot freezes the caller's identity facts for the new row. A nil
// identity port (pre-wiring) leaves the snapshot blank; a read failure is a
// persistence-classified failure rather than a blank snapshot.
func (t *T) resolveSnapshot(ctx context.Context, userID string) (api.SubjectSnapshot, error) {
	if t.subjects == nil {
		return api.SubjectSnapshot{UserID: userID}, nil
	}
	snapshot, err := t.subjects.Subject(ctx, userID)
	if err != nil {
		return api.SubjectSnapshot{}, storeErr(err)
	}
	snapshot.UserID = userID
	return snapshot, nil
}

// Mine pages the resolved caller's own submissions, newest first. The store is
// always scoped by the resolved owner, never by a payload field.
func (t *T) Mine(ctx context.Context, userID string, query api.MyFeedbackQuery) (api.FeedbackPage, error) {
	if err := internal.ValidateOwner(userID); err != nil {
		return api.FeedbackPage{}, err
	}
	page, pageSize := normalizePage(query.Page, query.PageSize)
	rows, total, err := t.store.PageByUser(ctx, userID, page, pageSize)
	if err != nil {
		return api.FeedbackPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.Feedback{}
	}
	return api.FeedbackPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// storeErr classifies a port error for the invariant layer: a missing row
// passes through unchanged, every other persistence failure wraps as
// ErrStoreUnavailable. The facade never inspects driver-level errors.
func storeErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrNotFound) {
		return api.ErrNotFound
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// normalizePage clamps page and page size onto the vocabulary of api/.
func normalizePage(page, pageSize int) (int, int) {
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
