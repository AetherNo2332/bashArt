package api

import (
	"context"
	"time"

	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// AnnouncementStore is the announcement persistence seam implemented by
// capability/announcements/store and injected by assembly/. The domain never
// imports its own adapter.
type AnnouncementStore interface {
	Create(ctx context.Context, ann Announcement, then func(tx.Tx) error) (Announcement, error)
	Update(ctx context.Context, ann Announcement, expectedRevision int64, then func(tx.Tx) error) (Announcement, error)
	Close(ctx context.Context, id string, closedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (Announcement, error)
	Page(ctx context.Context, query AdminAnnouncementQuery) ([]Announcement, int64, error)
	Feed(ctx context.Context, userID string) ([]AnnouncementFeedItem, int64, error)
	MarkRead(ctx context.Context, userID string, ids []string, at time.Time) error
	GetAnnouncement(ctx context.Context, id string) (Announcement, bool, error)
}

// BannerStore is the banner persistence seam.
type BannerStore interface {
	CreateBanner(ctx context.Context, banner BannerAnnouncement, then func(tx.Tx) error) (BannerAnnouncement, error)
	UpdateBanner(ctx context.Context, banner BannerAnnouncement, expectedRevision int64, then func(tx.Tx) error) (BannerAnnouncement, error)
	DeleteBanner(ctx context.Context, id string, then func(tx.Tx) error) error
	PageBanners(ctx context.Context, query AdminBannerQuery) ([]BannerAnnouncement, int64, error)
	ActiveBanners(ctx context.Context, now time.Time) ([]BannerAnnouncement, error)
	GetBanner(ctx context.Context, id string) (BannerAnnouncement, bool, error)
}

// Deps is the complete dependency statement of the capability. There is no
// option bag and no post-construction injection.
type Deps struct {
	Announcements AnnouncementStore
	Banners       BannerStore
	// Audit appends one governance entry inside the caller's write transaction.
	Audit audit.Sink
	// Now is injected so timestamps are deterministic in tests.
	Now func() time.Time
	// NewID mints the announcement / banner identity (UUIDv7 in production).
	NewID func() (string, error)
}
