// Package api is the only public surface of capability/announcements: the
// system announcement axis (feed, read marks, administration CRUD) and the
// banner notification axis (active banners, administration CRUD). It exports
// no entities, no store types and no functions.
package api

import (
	"context"
	"time"
)

// Announcement level vocabulary. A level is a display category, never an
// authorization decision.
const (
	LevelInfo     = "info"
	LevelSuccess  = "success"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// Announcement lifecycle vocabulary. Closed announcements are hidden from
// the authenticated feed but kept in the admin listing.
const (
	StatusActive = "active"
	StatusClosed = "closed"
)

// Banner notice-type vocabulary.
const (
	NoticeNotice   = "notice"
	NoticeActivity = "activity"
	NoticeUpdate   = "update"
	NoticeWarning  = "warning"
)

// Banner lifecycle vocabulary. An inactive banner is kept in the admin listing
// but never projected onto the public active axis.
const (
	BannerActive   = "active"
	BannerInactive = "inactive"
)

// Pagination bounds shared by both admin listings.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Announcement is one system announcement row.
type Announcement struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Content         string     `json:"content"`
	ImageResourceID string     `json:"image_resource_id,omitempty"`
	Level           string     `json:"level"`
	Pinned          bool       `json:"pinned"`
	Status          string     `json:"status"`
	CreatedBy       string     `json:"created_by"`
	Revision        int64      `json:"revision"`
	PublishedAt     time.Time  `json:"published_at"`
	ClosedAt        *time.Time `json:"closed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AnnouncementFeedItem pairs one announcement with the caller's read state.
type AnnouncementFeedItem struct {
	Announcement
	ReadAt *time.Time `json:"read_at,omitempty"`
}

// AnnouncementFeed is the authenticated caller's feed plus the unread count.
type AnnouncementFeed struct {
	Items       []AnnouncementFeedItem `json:"items"`
	UnreadCount int64                  `json:"unread_count"`
}

// AdminAnnouncementQuery pages and filters the admin announcement listing.
// Page is 1-based; an empty Keyword matches every title.
type AdminAnnouncementQuery struct {
	Page     int
	PageSize int
	Keyword  string
	Status   string
}

// AdminAnnouncementPage is one admin announcement page.
type AdminAnnouncementPage struct {
	Items    []Announcement `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// CreateAnnouncementInput is the administrator's publish payload.
type CreateAnnouncementInput struct {
	Title           string
	Content         string
	ImageResourceID string
	Level           string
	Pinned          bool
}

// UpdateAnnouncementInput is the administrator's partial update. A nil string
// or bool pointer leaves the field unchanged. ExpectedRevision must match the
// stored revision; a stale value is rejected with ErrRevisionConflict.
type UpdateAnnouncementInput struct {
	Title            *string
	Content          *string
	ImageResourceID  *string
	Level            *string
	Pinned           *bool
	ExpectedRevision int64 `json:"expected_revision"`
}

// BannerTitleRun is one styled segment of a banner title.
type BannerTitleRun struct {
	Text       string  `json:"text"`
	FontSize   float64 `json:"font_size,omitempty"`
	FontWeight string  `json:"font_weight,omitempty"`
	FontFamily string  `json:"font_family,omitempty"`
	Color      string  `json:"color,omitempty"`
}

// BannerAnnouncement is one active or scheduled banner.
type BannerAnnouncement struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	TitleRuns  []BannerTitleRun `json:"title_runs"`
	NoticeType string           `json:"notice_type"`
	Link       string           `json:"link,omitempty"`
	Status     string           `json:"status"`
	SortOrder  int              `json:"sort_order"`
	StartsAt   *time.Time       `json:"starts_at,omitempty"`
	EndsAt     *time.Time       `json:"ends_at,omitempty"`
	CreatedBy  string           `json:"created_by"`
	Revision   int64            `json:"revision"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

// AdminBannerQuery pages and filters the admin banner listing.
type AdminBannerQuery struct {
	Page     int
	PageSize int
	Keyword  string
	Status   string
}

// AdminBannerPage is one admin banner page.
type AdminBannerPage struct {
	Items    []BannerAnnouncement `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// CreateBannerInput is the administrator's banner creation payload.
type CreateBannerInput struct {
	Title      string
	TitleRuns  []BannerTitleRun
	NoticeType string
	Link       string
	Status     string
	SortOrder  int
	StartsAt   *time.Time
	EndsAt     *time.Time
}

// UpdateBannerInput is the administrator's partial banner update. A nil pointer
// leaves the field unchanged. ExpectedRevision must match the stored revision;
// a stale value is rejected with ErrRevisionConflict.
type UpdateBannerInput struct {
	Title            *string
	TitleRuns        []BannerTitleRun
	NoticeType       *string
	Link             *string
	Status           *string
	SortOrder        *int
	StartsAt         *time.Time
	EndsAt           *time.Time
	ExpectedRevision int64 `json:"expected_revision"`
}

// AnnouncementAdmin is the administrator's announcement write axis.
type AnnouncementAdmin interface {
	CreateAnnouncement(ctx context.Context, actor string, in CreateAnnouncementInput) (Announcement, error)
	UpdateAnnouncement(ctx context.Context, actor, id string, in UpdateAnnouncementInput) (Announcement, error)
	CloseAnnouncement(ctx context.Context, actor, id string, expectedRevision int64) (Announcement, error)
	PageAnnouncements(ctx context.Context, query AdminAnnouncementQuery) (AdminAnnouncementPage, error)
}

// AnnouncementReader is the authenticated caller's announcement axis.
type AnnouncementReader interface {
	Feed(ctx context.Context, userID string) (AnnouncementFeed, error)
	MarkRead(ctx context.Context, userID string, ids []string) error
}

// BannerAdmin is the administrator's banner write axis.
type BannerAdmin interface {
	CreateBanner(ctx context.Context, actor string, in CreateBannerInput) (BannerAnnouncement, error)
	UpdateBanner(ctx context.Context, actor, id string, in UpdateBannerInput) (BannerAnnouncement, error)
	DeleteBanner(ctx context.Context, actor, id string) error
	PageBanners(ctx context.Context, query AdminBannerQuery) (AdminBannerPage, error)
}

// BannerReader is the public banner axis.
type BannerReader interface {
	ActiveBanners(ctx context.Context) ([]BannerAnnouncement, error)
}
