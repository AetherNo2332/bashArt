// axis: feedback.triage | root: T

// Package triage enforces the administrator triage invariant: page every
// submission under the status / kind / keyword filter, record one handling
// decision (status, internal note, user-visible reply, handler, handling
// instant) and hard-delete one row. It holds no persistence of its own; the
// feedback store port is injected by the capability root.
package triage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/capability/feedback/triage/internal"
)

// store is the triage subpackage's own narrow persistence port.
type store interface {
	Get(ctx context.Context, id string) (api.Feedback, bool, error)
	Page(ctx context.Context, query api.AdminFeedbackQuery) ([]api.Feedback, int64, error)
	UpdateHandling(ctx context.Context, update api.HandlingUpdate) (api.Feedback, error)
	Delete(ctx context.Context, id string) error
}

// Deps is the triage invariant's dependency statement.
type Deps struct {
	Store store
	Now   func() time.Time
}

// T is the triage facade. All fields are immutable references, so every method
// is safe for concurrent use.
type T struct {
	store store
	now   func() time.Time
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("feedback/triage: Deps.Store is required")
	case deps.Now == nil:
		return nil, internal.Invalid("feedback/triage: Deps.Now is required")
	}
	return &T{store: deps.Store, now: deps.Now}, nil
}

// Page returns one administrator page filtered by status, kind and/or a
// free-text keyword. An unknown filter value is refused so a typo cannot
// masquerade as an empty result; an empty keyword matches every row.
func (t *T) Page(ctx context.Context, query api.AdminFeedbackQuery) (api.FeedbackPage, error) {
	status, kind, err := internal.NormalizeFilters(query.Status, query.Kind)
	if err != nil {
		return api.FeedbackPage{}, err
	}
	page, pageSize := normalizePage(query.Page, query.PageSize)
	rows, total, err := t.store.Page(ctx, api.AdminFeedbackQuery{
		Page: page, PageSize: pageSize, Status: status, Kind: kind,
		Keyword: strings.TrimSpace(query.Keyword),
	})
	if err != nil {
		return api.FeedbackPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.Feedback{}
	}
	return api.FeedbackPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// Handle records one triage decision: the new status, the optional internal
// note, the optional user-visible reply, the administrator actor and the
// handling instant. A nil Reply keeps the stored answer; a non-nil empty Reply
// clears both the answer and its stamp. A missing row is ErrNotFound and
// nothing is written.
func (t *T) Handle(ctx context.Context, actor, id string, in api.HandleFeedbackInput) (api.Feedback, error) {
	if err := internal.ValidateActor(actor); err != nil {
		return api.Feedback{}, err
	}
	if err := internal.ValidateID(id); err != nil {
		return api.Feedback{}, err
	}
	status, err := internal.NormalizeStatus(in.Status)
	if err != nil {
		return api.Feedback{}, err
	}
	if err := internal.ValidateNote(in.AdminNote); err != nil {
		return api.Feedback{}, err
	}
	if err := internal.ValidateReply(in.Reply); err != nil {
		return api.Feedback{}, err
	}
	existing, ok, err := t.store.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	now := t.now().UTC()
	note := existing.AdminNote
	if in.AdminNote != nil {
		note = strings.TrimSpace(*in.AdminNote)
	}
	reply, repliedAt := existing.Reply, existing.RepliedAt
	if in.Reply != nil {
		if reply = strings.TrimSpace(*in.Reply); reply == "" {
			repliedAt = nil
		} else {
			repliedAt = &now
		}
	}
	updated, err := t.store.UpdateHandling(ctx, api.HandlingUpdate{
		ID: existing.ID, Status: status, AdminNote: note,
		Reply: reply, RepliedAt: repliedAt,
		HandledBy: actor, HandledAt: now, UpdatedAt: now,
	})
	if err != nil {
		return api.Feedback{}, storeErr(err)
	}
	return updated, nil
}

// Delete hard-deletes one row. Nothing is archived: closed is the terminal
// lifecycle state, so an explicit delete is final. A missing row is ErrNotFound.
func (t *T) Delete(ctx context.Context, actor, id string) error {
	if err := internal.ValidateActor(actor); err != nil {
		return err
	}
	if err := internal.ValidateID(id); err != nil {
		return err
	}
	if err := t.store.Delete(ctx, strings.TrimSpace(id)); err != nil {
		return storeErr(err)
	}
	return nil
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
