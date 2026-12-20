// Package announcements is the root of the announcements capability. The
// module joins the announcement and banner invariant subpackages; it owns no
// persistence, no HTTP and no business rule of its own.
package announcements

import (
	"context"
	"time"

	"bashart/backend/capability/announcements/announcement"
	"bashart/backend/capability/announcements/api"
	"bashart/backend/capability/announcements/banner"
	"bashart/backend/foundation/audit"
)

// Deps is the capability root's complete dependency statement.
type Deps struct {
	Announcements api.AnnouncementStore
	Banners       api.BannerStore
	Audit         audit.Sink
	Now           func() time.Time
	NewID         func() (string, error)
}

// Module is the composition root of the announcements capability.
type Module struct {
	announcements *announcement.T
	banners       *banner.T
}

var (
	_ api.AnnouncementAdmin  = (*Module)(nil)
	_ api.AnnouncementReader = (*Module)(nil)
	_ api.BannerAdmin        = (*Module)(nil)
	_ api.BannerReader       = (*Module)(nil)
)

// New validates the ports and wires the two invariant subpackages.
func New(deps Deps) (*Module, error) {
	ann, err := announcement.New(announcement.Deps{
		Store: deps.Announcements, Audit: deps.Audit, Now: deps.Now, NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	ban, err := banner.New(banner.Deps{
		Store: deps.Banners, Audit: deps.Audit, Now: deps.Now, NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	return &Module{announcements: ann, banners: ban}, nil
}

// ---------------------------------------------------------------------------
// Announcement administration
// ---------------------------------------------------------------------------

// CreateAnnouncement publishes one announcement.
func (m *Module) CreateAnnouncement(ctx context.Context, actor string, in api.CreateAnnouncementInput) (api.Announcement, error) {
	return m.announcements.Create(ctx, actor, in)
}

// UpdateAnnouncement merges a partial update onto an announcement.
func (m *Module) UpdateAnnouncement(ctx context.Context, actor, id string, in api.UpdateAnnouncementInput) (api.Announcement, error) {
	return m.announcements.Update(ctx, actor, id, in)
}

// CloseAnnouncement closes an active announcement at the expected revision.
func (m *Module) CloseAnnouncement(ctx context.Context, actor, id string, expectedRevision int64) (api.Announcement, error) {
	return m.announcements.Close(ctx, actor, id, expectedRevision)
}

// PageAnnouncements returns one admin announcement page.
func (m *Module) PageAnnouncements(ctx context.Context, query api.AdminAnnouncementQuery) (api.AdminAnnouncementPage, error) {
	return m.announcements.Page(ctx, query)
}

// ---------------------------------------------------------------------------
// Announcement reader axis
// ---------------------------------------------------------------------------

// Feed returns the authenticated caller's announcement feed.
func (m *Module) Feed(ctx context.Context, userID string) (api.AnnouncementFeed, error) {
	return m.announcements.Feed(ctx, userID)
}

// MarkRead records the caller's read marks.
func (m *Module) MarkRead(ctx context.Context, userID string, ids []string) error {
	return m.announcements.MarkRead(ctx, userID, ids)
}

// ---------------------------------------------------------------------------
// Banner administration
// ---------------------------------------------------------------------------

// CreateBanner inserts one banner.
func (m *Module) CreateBanner(ctx context.Context, actor string, in api.CreateBannerInput) (api.BannerAnnouncement, error) {
	return m.banners.Create(ctx, actor, in)
}

// UpdateBanner merges a partial banner update.
func (m *Module) UpdateBanner(ctx context.Context, actor, id string, in api.UpdateBannerInput) (api.BannerAnnouncement, error) {
	return m.banners.Update(ctx, actor, id, in)
}

// DeleteBanner removes one banner.
func (m *Module) DeleteBanner(ctx context.Context, actor, id string) error {
	return m.banners.Delete(ctx, actor, id)
}

// PageBanners returns one admin banner page.
func (m *Module) PageBanners(ctx context.Context, query api.AdminBannerQuery) (api.AdminBannerPage, error) {
	return m.banners.Page(ctx, query)
}

// ActiveBanners returns the public active banner axis.
func (m *Module) ActiveBanners(ctx context.Context) ([]api.BannerAnnouncement, error) {
	return m.banners.Active(ctx)
}
