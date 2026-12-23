// axis: announcements.announcement | root: T

// Package announcement enforces the system announcement invariant: publish,
// update, close, the authenticated feed and the per-user read marks. It holds
// no persistence of its own; the announcement store port is injected by the
// capability root.
package announcement

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/announcements/announcement/internal"
	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// store is the announcement subpackage's own narrow persistence port.
type store interface {
	Create(ctx context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error)
	Update(ctx context.Context, ann api.Announcement, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error)
	Close(ctx context.Context, id string, closedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error)
	Page(ctx context.Context, query api.AdminAnnouncementQuery) ([]api.Announcement, int64, error)
	Feed(ctx context.Context, userID string) ([]api.AnnouncementFeedItem, int64, error)
	MarkRead(ctx context.Context, userID string, ids []string, at time.Time) error
	GetAnnouncement(ctx context.Context, id string) (api.Announcement, bool, error)
}

// Deps is the announcement invariant's dependency statement.
type Deps struct {
	Store store
	Audit audit.Sink
	Now   func() time.Time
	NewID func() (string, error)
}

// T is the announcement facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	store store
	audit audit.Sink
	now   func() time.Time
	newID func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("announcement: Deps.Store is required")
	case deps.Audit == nil:
		return nil, internal.Invalid("announcement: Deps.Audit is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, internal.Invalid("announcement: Deps.Now and Deps.NewID are required")
	}
	return &T{store: deps.Store, audit: deps.Audit, now: deps.Now, newID: deps.NewID}, nil
}

// Create publishes one announcement under the administrator actor.
func (t *T) Create(ctx context.Context, actor string, in api.CreateAnnouncementInput) (api.Announcement, error) {
	if err := internal.ValidateCreate(in); err != nil {
		return api.Announcement{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.Announcement{}, err
	}
	now := t.now().UTC()
	ann := api.Announcement{
		ID:              id,
		Title:           strings.TrimSpace(in.Title),
		Content:         strings.TrimSpace(in.Content),
		ImageResourceID: strings.TrimSpace(in.ImageResourceID),
		Level:           internal.NormalizeLevel(in.Level),
		Pinned:          in.Pinned,
		Status:          api.StatusActive,
		CreatedBy:       actor,
		Revision:        1,
		PublishedAt:     now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "announcements.create",
			TargetType:  "announcement",
			TargetID:    ann.ID,
			Summary:     "publish announcement",
		})
	}
	created, err := t.store.Create(ctx, ann, then)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	return created, nil
}

// Update merges a partial update onto the existing announcement. The write is
// a compare-and-swap on the stored revision: a stale expected revision returns
// ErrRevisionConflict and never overwrites the winner.
func (t *T) Update(ctx context.Context, actor, id string, in api.UpdateAnnouncementInput) (api.Announcement, error) {
	if err := internal.ValidateUpdate(in); err != nil {
		return api.Announcement{}, err
	}
	existing, ok, err := t.store.GetAnnouncement(ctx, id)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if existing.Revision != in.ExpectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	if in.Title != nil {
		existing.Title = strings.TrimSpace(*in.Title)
	}
	if in.Content != nil {
		existing.Content = strings.TrimSpace(*in.Content)
	}
	if in.ImageResourceID != nil {
		existing.ImageResourceID = strings.TrimSpace(*in.ImageResourceID)
	}
	if in.Level != nil {
		existing.Level = internal.NormalizeLevel(*in.Level)
	}
	if in.Pinned != nil {
		existing.Pinned = *in.Pinned
	}
	existing.UpdatedAt = t.now().UTC()
	existing.Revision = nextRevision(in.ExpectedRevision)
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "announcements.update",
			TargetType:  "announcement",
			TargetID:    existing.ID,
			Summary:     "update announcement",
		})
	}
	updated, err := t.store.Update(ctx, existing, in.ExpectedRevision, then)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	return updated, nil
}

// Close marks an active announcement closed. A closed announcement stays in
// the admin listing but leaves the authenticated feed. Closing requires the
// revision the administrator read; an already-closed announcement at that
// revision is returned unchanged, while a stale revision is a conflict.
func (t *T) Close(ctx context.Context, actor, id string, expectedRevision int64) (api.Announcement, error) {
	if err := internal.ValidateExpectedRevision(expectedRevision); err != nil {
		return api.Announcement{}, err
	}
	existing, ok, err := t.store.GetAnnouncement(ctx, id)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	if existing.Status == api.StatusClosed {
		return existing, nil
	}
	closedAt := t.now().UTC()
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "announcements.close",
			TargetType:  "announcement",
			TargetID:    id,
			Summary:     "close announcement",
		})
	}
	closed, err := t.store.Close(ctx, id, closedAt, expectedRevision, then)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	return closed, nil
}

// Page returns one admin announcement page.
func (t *T) Page(ctx context.Context, query api.AdminAnnouncementQuery) (api.AdminAnnouncementPage, error) {
	page, pageSize := normalizeQuery(query.Page, query.PageSize)
	rows, total, err := t.store.Page(ctx, api.AdminAnnouncementQuery{
		Page: page, PageSize: pageSize, Keyword: strings.TrimSpace(query.Keyword), Status: strings.TrimSpace(query.Status),
	})
	if err != nil {
		return api.AdminAnnouncementPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.Announcement{}
	}
	return api.AdminAnnouncementPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// Feed returns the authenticated caller's announcement feed with the unread
// count.
func (t *T) Feed(ctx context.Context, userID string) (api.AnnouncementFeed, error) {
	items, unread, err := t.store.Feed(ctx, userID)
	if err != nil {
		return api.AnnouncementFeed{}, storeErr(err)
	}
	if items == nil {
		items = []api.AnnouncementFeedItem{}
	}
	return api.AnnouncementFeed{Items: items, UnreadCount: unread}, nil
}

// MarkRead records the caller's read state for the given announcement ids.
// Duplicates and blanks are dropped before the store is called.
func (t *T) MarkRead(ctx context.Context, userID string, ids []string) error {
	seen := make(map[string]bool, len(ids))
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil
	}
	if err := t.store.MarkRead(ctx, userID, cleaned, t.now().UTC()); err != nil {
		return storeErr(err)
	}
	return nil
}

// nextRevision returns the next optimistic-version number. A zero or negative
// value (a row created before the revision column existed) seeds at 1; every
// later write bumps the stored number by one.
func nextRevision(current int64) int64 {
	if current < 1 {
		return 1
	}
	return current + 1
}

// storeErr classifies a port error for the invariant layer: the store
// translates a missing row into api.ErrNotFound and a lost compare-and-swap
// into api.ErrRevisionConflict, both of which pass through unchanged; every
// other persistence failure wraps as ErrStoreUnavailable. The facade never
// inspects driver-level errors such as sql.ErrNoRows.
func storeErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrNotFound) {
		return api.ErrNotFound
	}
	if errors.Is(err, api.ErrRevisionConflict) {
		return api.ErrRevisionConflict
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

func normalizeQuery(page, pageSize int) (int, int) {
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
