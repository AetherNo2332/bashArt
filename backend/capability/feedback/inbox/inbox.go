// Package inbox owns the feedback inbox invariant: submission validation,
// per-user isolation, status transition enforcement, optimistic CAS updates,
// archival, deletion and same-transaction administrative auditing.
package inbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/capability/feedback/inbox/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type store interface {
	Create(ctx context.Context, fb api.Feedback, then func(tx.Tx) error) (api.Feedback, error)
	Get(ctx context.Context, id string) (api.Feedback, bool, error)
	ListMine(ctx context.Context, userID string, query api.ListMineQuery) ([]api.Feedback, int64, error)
	AdminList(ctx context.Context, query api.AdminListQuery) ([]api.Feedback, int64, error)
	Update(ctx context.Context, fb api.Feedback, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error)
	Archive(ctx context.Context, id string, archivedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error)
	Delete(ctx context.Context, id string, then func(tx.Tx) error) error
}

type clock interface {
	Now() time.Time
}

type idGen interface {
	NewID() (string, error)
}

type adminCheck interface {
	IsAdmin(ctx context.Context, actor string) (bool, error)
}

// Deps is the inbox invariant's complete dependency statement.
type Deps struct {
	Store      store
	Audit      audit.Sink
	Clock      clock
	IDGen      idGen
	AdminCheck adminCheck
}

// T is the feedback inbox facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	store store
	audit audit.Sink
	clock clock
	idGen idGen
	admin adminCheck
}

// New validates the injected ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("inbox: Deps.Store is required")
	case deps.Audit == nil:
		return nil, internal.Invalid("inbox: Deps.Audit is required")
	case deps.Clock == nil || deps.IDGen == nil:
		return nil, internal.Invalid("inbox: Deps.Clock and Deps.IDGen are required")
	case deps.AdminCheck == nil:
		return nil, internal.Invalid("inbox: Deps.AdminCheck is required")
	}
	return &T{
		store: deps.Store,
		audit: deps.Audit,
		clock: deps.Clock,
		idGen: deps.IDGen,
		admin: deps.AdminCheck,
	}, nil
}

// Submit validates and persists one feedback item for actor.
func (t *T) Submit(ctx context.Context, actor string, req api.SubmitRequest) (api.Feedback, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.Feedback{}, api.ErrUnauthenticated
	}
	category, title, content, err := internal.ValidateSubmit(req)
	if err != nil {
		return api.Feedback{}, err
	}
	id, err := t.idGen.NewID()
	if err != nil {
		return api.Feedback{}, fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
	now := t.clock.Now().UTC()
	fb := api.Feedback{
		ID:        id,
		UserID:    actor,
		Category:  category,
		Title:     title,
		Content:   content,
		Status:    api.StatusOpen,
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	created, err := t.store.Create(ctx, fb, nil)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	return created, nil
}

// ListMine returns one page of feedback items owned by userID.
func (t *T) ListMine(ctx context.Context, userID string, query api.ListMineQuery) (api.FeedbackPage, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return api.FeedbackPage{}, api.ErrUnauthenticated
	}
	status, err := internal.ValidateStatusFilter(query.Status)
	if err != nil {
		return api.FeedbackPage{}, err
	}
	page, pageSize := internal.NormalizePagination(query.Page, query.PageSize)
	rows, total, err := t.store.ListMine(ctx, userID, api.ListMineQuery{
		Page: page, PageSize: pageSize, Status: status,
	})
	if err != nil {
		return api.FeedbackPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.Feedback{}
	}
	return api.FeedbackPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminList returns one filtered page of all feedback items.
func (t *T) AdminList(ctx context.Context, query api.AdminListQuery) (api.FeedbackPage, error) {
	status, err := internal.ValidateStatusFilter(query.Status)
	if err != nil {
		return api.FeedbackPage{}, err
	}
	category, err := internal.ValidateCategoryFilter(query.Category)
	if err != nil {
		return api.FeedbackPage{}, err
	}
	page, pageSize := internal.NormalizePagination(query.Page, query.PageSize)
	rows, total, err := t.store.AdminList(ctx, api.AdminListQuery{
		Page:     page,
		PageSize: pageSize,
		Status:   status,
		Category: category,
		UserID:   strings.TrimSpace(query.UserID),
		Keyword:  strings.TrimSpace(query.Keyword),
	})
	if err != nil {
		return api.FeedbackPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.Feedback{}
	}
	return api.FeedbackPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminGet returns one feedback item by id.
func (t *T) AdminGet(ctx context.Context, id string) (api.Feedback, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return api.Feedback{}, internal.Invalid("id is required")
	}
	fb, ok, err := t.store.Get(ctx, id)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	return fb, nil
}

// AdminUpdate updates status and/or admin_reply under optimistic CAS and
// records an audit entry inside the same transaction.
func (t *T) AdminUpdate(ctx context.Context, actor, id string, req api.AdminUpdateRequest) (api.Feedback, error) {
	actor, err := t.requireAdmin(ctx, actor)
	if err != nil {
		return api.Feedback{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return api.Feedback{}, internal.Invalid("id is required")
	}
	status, reply, err := internal.ValidateAdminUpdate(req)
	if err != nil {
		return api.Feedback{}, err
	}
	existing, ok, err := t.store.Get(ctx, id)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if existing.Revision != req.ExpectedRevision {
		return api.Feedback{}, internal.Conflict("revision mismatch")
	}
	if existing.Status == api.StatusArchived {
		return api.Feedback{}, internal.Conflict("archived feedback cannot be modified")
	}
	now := t.clock.Now().UTC()
	if status != nil {
		if err := internal.ValidateTransition(existing.Status, *status); err != nil {
			return api.Feedback{}, err
		}
		existing.Status = *status
		if *status == api.StatusArchived {
			existing.ArchivedAt = &now
		}
	}
	if reply != nil {
		existing.AdminReply = *reply
		if *reply == "" {
			existing.RepliedBy = ""
			existing.RepliedAt = nil
		} else {
			existing.RepliedBy = actor
			existing.RepliedAt = &now
		}
	}
	existing.UpdatedAt = now
	existing.Revision = req.ExpectedRevision + 1

	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "feedback.update",
			TargetType:  "feedback",
			TargetID:    existing.ID,
			Summary:     "update feedback",
			CreatedAt:   now,
		})
	}
	updated, err := t.store.Update(ctx, existing, req.ExpectedRevision, then)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	return updated, nil
}

// AdminArchive transitions a feedback item to archived under optimistic CAS.
// Archiving an already-archived item at the expected revision is idempotent.
func (t *T) AdminArchive(ctx context.Context, actor, id string, expectedRevision int64) (api.Feedback, error) {
	actor, err := t.requireAdmin(ctx, actor)
	if err != nil {
		return api.Feedback{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return api.Feedback{}, internal.Invalid("id is required")
	}
	if err := internal.ValidateExpectedRevision(expectedRevision); err != nil {
		return api.Feedback{}, err
	}
	existing, ok, err := t.store.Get(ctx, id)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return api.Feedback{}, internal.Conflict("revision mismatch")
	}
	if existing.Status == api.StatusArchived {
		return existing, nil
	}
	now := t.clock.Now().UTC()
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "feedback.archive",
			TargetType:  "feedback",
			TargetID:    id,
			Summary:     "archive feedback",
			CreatedAt:   now,
		})
	}
	archived, err := t.store.Archive(ctx, id, now, expectedRevision, then)
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	return archived, nil
}

// AdminDelete removes one feedback item and appends an audit entry inside the
// same transaction.
func (t *T) AdminDelete(ctx context.Context, actor, id string) error {
	actor, err := t.requireAdmin(ctx, actor)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return internal.Invalid("id is required")
	}
	now := t.clock.Now().UTC()
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "feedback.delete",
			TargetType:  "feedback",
			TargetID:    id,
			Summary:     "delete feedback",
			CreatedAt:   now,
		})
	}
	if err := t.store.Delete(ctx, id, then); err != nil {
		return storeErr(err)
	}
	return nil
}

func (t *T) requireAdmin(ctx context.Context, actor string) (string, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "", api.ErrUnauthenticated
	}
	allowed, err := t.admin.IsAdmin(ctx, actor)
	if err != nil {
		return "", fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
	if !allowed {
		return "", api.ErrForbidden
	}
	return actor, nil
}

func storeErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, api.ErrNotFound):
		return api.ErrNotFound
	case errors.Is(err, api.ErrConflict):
		return err
	case errors.Is(err, api.ErrInvalid):
		return err
	default:
		return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
}
