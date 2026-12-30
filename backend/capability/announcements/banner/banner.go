// axis: announcements.banner | root: T

// Package banner enforces the persistent banner notification invariant: admin
// create/update/delete/list and the public active-axis projection. It holds no
// persistence of its own; the banner store port is injected by the capability
// root.
package banner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/capability/announcements/banner/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// store is the banner subpackage's own narrow persistence port.
type store interface {
	CreateBanner(ctx context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error)
	UpdateBanner(ctx context.Context, banner api.BannerAnnouncement, expectedRevision int64, then func(tx.Tx) error) (api.BannerAnnouncement, error)
	DeleteBanner(ctx context.Context, id string, then func(tx.Tx) error) error
	PageBanners(ctx context.Context, query api.AdminBannerQuery) ([]api.BannerAnnouncement, int64, error)
	ActiveBanners(ctx context.Context, now time.Time) ([]api.BannerAnnouncement, error)
	GetBanner(ctx context.Context, id string) (api.BannerAnnouncement, bool, error)
}

// Deps is the banner invariant's dependency statement.
type Deps struct {
	Store store
	Audit audit.Sink
	Now   func() time.Time
	NewID func() (string, error)
}

// T is the banner facade. All fields are immutable references.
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
		return nil, internal.Invalid("banner: Deps.Store is required")
	case deps.Audit == nil:
		return nil, internal.Invalid("banner: Deps.Audit is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, internal.Invalid("banner: Deps.Now and Deps.NewID are required")
	}
	return &T{store: deps.Store, audit: deps.Audit, now: deps.Now, newID: deps.NewID}, nil
}

// Create inserts one banner under the administrator actor.
func (t *T) Create(ctx context.Context, actor string, in api.CreateBannerInput) (api.BannerAnnouncement, error) {
	if err := internal.ValidateCreate(in); err != nil {
		return api.BannerAnnouncement{}, err
	}
	noticeType, err := internal.ValidateNoticeType(in.NoticeType)
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	status, err := internal.ValidateStatus(in.Status)
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	now := t.now().UTC()
	banner := api.BannerAnnouncement{
		ID:         id,
		Title:      strings.TrimSpace(in.Title),
		TitleRuns:  normalizeRuns(in.TitleRuns),
		NoticeType: noticeType,
		Link:       strings.TrimSpace(in.Link),
		Status:     status,
		SortOrder:  in.SortOrder,
		StartsAt:   in.StartsAt,
		EndsAt:     in.EndsAt,
		CreatedBy:  actor,
		Revision:   1,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "banner.create",
			TargetType:  "banner",
			TargetID:    banner.ID,
			Summary:     "create banner",
		})
	}
	created, err := t.store.CreateBanner(ctx, banner, then)
	if err != nil {
		return api.BannerAnnouncement{}, storeErr(err)
	}
	return created, nil
}

// Update merges a partial update onto the existing banner. The write is a
// compare-and-swap on the stored revision: a stale expected revision returns
// ErrRevisionConflict and never overwrites the winner.
func (t *T) Update(ctx context.Context, actor, id string, in api.UpdateBannerInput) (api.BannerAnnouncement, error) {
	if err := internal.ValidateUpdate(in); err != nil {
		return api.BannerAnnouncement{}, err
	}
	existing, ok, err := t.store.GetBanner(ctx, id)
	if err != nil {
		return api.BannerAnnouncement{}, storeErr(err)
	}
	if !ok {
		return api.BannerAnnouncement{}, api.ErrNotFound
	}
	if existing.Revision != in.ExpectedRevision {
		return api.BannerAnnouncement{}, api.ErrRevisionConflict
	}
	if in.Title != nil {
		existing.Title = strings.TrimSpace(*in.Title)
	}
	if in.TitleRuns != nil {
		existing.TitleRuns = normalizeRuns(in.TitleRuns)
	}
	if in.NoticeType != nil {
		noticeType, ntErr := internal.ValidateNoticeType(*in.NoticeType)
		if ntErr != nil {
			return api.BannerAnnouncement{}, ntErr
		}
		existing.NoticeType = noticeType
	}
	if in.Link != nil {
		existing.Link = strings.TrimSpace(*in.Link)
	}
	if in.Status != nil {
		status, stErr := internal.ValidateStatus(*in.Status)
		if stErr != nil {
			return api.BannerAnnouncement{}, stErr
		}
		existing.Status = status
	}
	if in.SortOrder != nil {
		existing.SortOrder = *in.SortOrder
	}
	if in.StartsAt != nil {
		existing.StartsAt = in.StartsAt
	}
	if in.EndsAt != nil {
		existing.EndsAt = in.EndsAt
	}
	if err := internal.ValidateWindowTimes(existing.StartsAt, existing.EndsAt); err != nil {
		return api.BannerAnnouncement{}, err
	}
	existing.UpdatedAt = t.now().UTC()
	existing.Revision = nextRevision(in.ExpectedRevision)
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "banner.update",
			TargetType:  "banner",
			TargetID:    existing.ID,
			Summary:     "update banner",
		})
	}
	updated, err := t.store.UpdateBanner(ctx, existing, in.ExpectedRevision, then)
	if err != nil {
		return api.BannerAnnouncement{}, storeErr(err)
	}
	return updated, nil
}

// Delete removes one banner. The caller is the administrator actor recorded in
// the audit entry.
func (t *T) Delete(ctx context.Context, actor, id string) error {
	existing, ok, err := t.store.GetBanner(ctx, id)
	if err != nil {
		return storeErr(err)
	}
	if !ok {
		return api.ErrNotFound
	}
	then := func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      "banner.delete",
			TargetType:  "banner",
			TargetID:    existing.ID,
			Summary:     "delete banner",
		})
	}
	if err := t.store.DeleteBanner(ctx, id, then); err != nil {
		return storeErr(err)
	}
	return nil
}

// Page returns one admin banner page.
func (t *T) Page(ctx context.Context, query api.AdminBannerQuery) (api.AdminBannerPage, error) {
	page, pageSize := normalizeQuery(query.Page, query.PageSize)
	rows, total, err := t.store.PageBanners(ctx, api.AdminBannerQuery{
		Page: page, PageSize: pageSize, Keyword: strings.TrimSpace(query.Keyword), Status: strings.TrimSpace(query.Status),
	})
	if err != nil {
		return api.AdminBannerPage{}, storeErr(err)
	}
	if rows == nil {
		rows = []api.BannerAnnouncement{}
	}
	return api.AdminBannerPage{Items: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// Active returns the banners projected onto the public active axis: active
// status, within the configured display window, ordered by sort order then
// creation time.
func (t *T) Active(ctx context.Context) ([]api.BannerAnnouncement, error) {
	rows, err := t.store.ActiveBanners(ctx, t.now().UTC())
	if err != nil {
		return nil, storeErr(err)
	}
	if rows == nil {
		rows = []api.BannerAnnouncement{}
	}
	return rows, nil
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

func normalizeRuns(runs []api.BannerTitleRun) []api.BannerTitleRun {
	if len(runs) == 0 {
		return nil
	}
	out := make([]api.BannerTitleRun, 0, len(runs))
	for _, run := range runs {
		run.Text = strings.TrimSpace(run.Text)
		out = append(out, run)
	}
	return out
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
