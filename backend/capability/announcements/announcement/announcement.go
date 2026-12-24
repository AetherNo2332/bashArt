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
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/tx"
)

// references is the announcement subpackage's own narrow ledger port. It
// mirrors the capability-level api.AssetReferences contract; the assembly
// injects the assets Module.
type references interface {
	ResourceByID(ctx context.Context, resourceID string) (api.ImageResource, error)
	AcquireReference(ctx context.Context, ownerUserID, refID, resourceID, kind string) error
	ReleaseReference(ctx context.Context, ownerUserID, refID string) error
	ReferenceDetails(ctx context.Context, resourceID string) ([]api.ImageReference, error)
}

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
	Store      store
	Audit      audit.Sink
	References references
	Now        func() time.Time
	NewID      func() (string, error)
}

// T is the announcement facade. All fields are immutable references, so every
// method is safe for concurrent use.
type T struct {
	store      store
	audit      audit.Sink
	references references
	now        func() time.Time
	newID      func() (string, error)
}

// New validates the ports and freezes them. The reference ledger may be nil
// only while no announcement attaches an image; an image id on a nil ledger
// fails closed.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("announcement: Deps.Store is required")
	case deps.Audit == nil:
		return nil, internal.Invalid("announcement: Deps.Audit is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, internal.Invalid("announcement: Deps.Now and Deps.NewID are required")
	}
	return &T{
		store: deps.Store, audit: deps.Audit, references: deps.References,
		now: deps.Now, newID: deps.NewID,
	}, nil
}

// Create publishes one announcement under the administrator actor.
func (t *T) Create(ctx context.Context, actor string, in api.CreateAnnouncementInput) (api.Announcement, error) {
	if err := internal.ValidateCreate(in); err != nil {
		return api.Announcement{}, err
	}
	level, err := internal.ValidateLevel(in.Level)
	if err != nil {
		return api.Announcement{}, err
	}
	imageID := strings.TrimSpace(in.ImageResourceID)
	if err := t.validateImage(ctx, imageID); err != nil {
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
		ImageResourceID: imageID,
		Level:           level,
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
	if imageID != "" {
		if err := t.references.AcquireReference(
			ctx, api.AssetOwnerAnnouncement, created.ID, imageID, api.AssetReferenceKindAnnouncement,
		); err != nil {
			return api.Announcement{}, classifyAssetErr(err)
		}
	}
	return created, nil
}

// Update merges a partial update onto the existing announcement and re-publishes
// it: the row returns to the active axis, the close marker clears, the publish
// timestamp refreshes and every prior read mark is deleted inside the write
// transaction, so the announcement reads as unread again. The write is a
// compare-and-swap on the stored revision: a stale expected revision returns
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
	oldImage := existing.ImageResourceID
	newImage := oldImage
	if in.ImageResourceID != nil {
		newImage = strings.TrimSpace(*in.ImageResourceID)
	}
	if err := t.validateImage(ctx, newImage); err != nil {
		return api.Announcement{}, err
	}
	if in.Title != nil {
		existing.Title = strings.TrimSpace(*in.Title)
	}
	if in.Content != nil {
		existing.Content = strings.TrimSpace(*in.Content)
	}
	existing.ImageResourceID = newImage
	if in.Level != nil {
		level, lvlErr := internal.ValidateLevel(*in.Level)
		if lvlErr != nil {
			return api.Announcement{}, lvlErr
		}
		existing.Level = level
	}
	if in.Pinned != nil {
		existing.Pinned = *in.Pinned
	}
	now := t.now().UTC()
	// Re-publish: active again, no close marker, refreshed publish time.
	existing.Status = api.StatusActive
	existing.ClosedAt = nil
	existing.PublishedAt = now
	existing.UpdatedAt = now
	existing.Revision = nextRevision(in.ExpectedRevision)
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "announcements.update",
			TargetType:  "announcement",
			TargetID:    existing.ID,
			Summary:     "republish announcement",
		})
	}
	updated, err := t.store.Update(ctx, existing, in.ExpectedRevision, then)
	if err != nil {
		return api.Announcement{}, storeErr(err)
	}
	if oldImage != newImage {
		if oldImage != "" {
			if err := t.releaseImage(ctx, updated.ID, oldImage); err != nil {
				return api.Announcement{}, err
			}
		}
		if newImage != "" {
			if err := t.references.AcquireReference(
				ctx, api.AssetOwnerAnnouncement, updated.ID, newImage, api.AssetReferenceKindAnnouncement,
			); err != nil {
				return api.Announcement{}, classifyAssetErr(err)
			}
		}
	}
	return updated, nil
}

// validateImage resolves the attached image through the assets ledger and
// rejects anything missing, not ready or not an image. A nil ledger fails
// closed when an id is supplied.
func (t *T) validateImage(ctx context.Context, imageID string) error {
	if imageID == "" {
		return nil
	}
	if t.references == nil {
		return fmt.Errorf("%w: assets reference ledger is not wired", api.ErrStoreUnavailable)
	}
	res, err := t.references.ResourceByID(ctx, imageID)
	if err != nil {
		return classifyAssetErr(err)
	}
	if res.Kind != api.AssetKindImage {
		return fmt.Errorf("%w: attached resource is not an image", api.ErrInvalidRequest)
	}
	if res.Status != api.AssetStatusReady {
		return fmt.Errorf("%w: attached resource is not ready", api.ErrInvalidRequest)
	}
	return nil
}

// releaseImage arbitrates the old image binding against the assets ledger and
// releases only this announcement's own row; another owner's binding and the
// resource itself stay intact.
func (t *T) releaseImage(ctx context.Context, annID, imageID string) error {
	if t.references == nil {
		return nil
	}
	if _, err := t.references.ReferenceDetails(ctx, imageID); err != nil {
		return classifyAssetErr(err)
	}
	if err := t.references.ReleaseReference(ctx, api.AssetOwnerAnnouncement, annID); err != nil {
		return classifyAssetErr(err)
	}
	return nil
}

// classifyAssetErr maps a reference-ledger error onto the capability's own
// classified sentinels; an unclassified failure wraps as store unavailable.
func classifyAssetErr(err error) error {
	switch {
	case errors.Is(err, api.ErrNotFound), errclass.ClassOf(err) == errclass.ClassNotFound:
		return api.ErrNotFound
	case errors.Is(err, api.ErrInvalidRequest), errclass.ClassOf(err) == errclass.ClassInvalid:
		return api.ErrInvalidRequest
	default:
		return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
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
