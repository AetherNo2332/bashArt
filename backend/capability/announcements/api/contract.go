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

// Length ceilings (measured in runes, not bytes). These constants are the
// single source of truth; the frontend mirrors them through the declaration
// ledger three-piece chain (backend api constant → generated artifact →
// byte-stale check; see docs/design/gen2/declaration-ledger.md §2,
// DEBT-ADMIN-DECL-01). Do not add a second ceiling table in the domain or in
// the frontend.
const (
	// MaxTitleRunes bounds the announcement title and the banner plain title.
	MaxTitleRunes = 120
	// MaxContentRunes bounds the announcement Markdown body.
	MaxContentRunes = 4000
	// MaxImageIDRunes bounds the announcement image resource id pointer.
	MaxImageIDRunes = 64
)

// Banner title-run style whitelist. Unknown sizes, weights, families or
// colors are rejected fail-closed rather than defaulted; the vocabulary below
// is the one source of truth, mirrored by the frontend through the declaration
// ledger chain.
const (
	// BannerFontSizeMin/Max bound one title-run font size.
	BannerFontSizeMin = 10
	BannerFontSizeMax = 20
	// MaxBannerTitleRuns bounds the number of styled segments in one banner.
	MaxBannerTitleRuns = 60
	// MaxBannerLinkRunes bounds one banner link.
	MaxBannerLinkRunes = 500
)

// Banner font-weight vocabulary.
const (
	BannerWeightNormal   = "400"
	BannerWeightMedium   = "500"
	BannerWeightSemiBold = "600"
	BannerWeightBold     = "700"
)

// Banner font-family vocabulary.
const (
	BannerFamilySans  = "sans"
	BannerFamilySerif = "serif"
	BannerFamilyMono  = "mono"
)

// Announcement image fact vocabulary. The lifecycle facts themselves are
// owned by capability/assets; this package only states the gate it enforces.
const (
	// AssetKindImage is the only resource kind an announcement may attach.
	AssetKindImage = "image"
	// AssetStatusReady is the only resource status eligible for attachment.
	AssetStatusReady = "ready"
)

// AssetReferenceKindAnnouncement is the ledger Kind attached to every
// announcement-owned durable asset reference.
const AssetReferenceKindAnnouncement = "公告"

// AssetOwnerAnnouncement is the system owner recorded on announcement-owned
// durable asset references.
const AssetOwnerAnnouncement = "announcement"

// ImageResource is the narrow read projection of one assets resource used by
// the announcement image gate. It carries only the facts the gate needs; the
// assets capability owns the resource row, the bytes and any URL signing.
// seam: announcements/announcement / 跨域 assets 资源窄读投影，不出 wire
type ImageResource struct {
	ID     string
	Kind   string
	Status string
}

// ImageReference is the narrow projection of one assets ledger binding.
// seam: announcements/announcement / 跨域 assets 账本绑定窄读投影，不出 wire
type ImageReference struct {
	Kind string
	ID   string
}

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

// MarkReadInput is the authenticated caller's mark-read payload.
type MarkReadInput struct {
	AnnouncementIDs []string `json:"announcement_ids"`
}

// MarkReadResult is the mark-read receipt: marked_read is true on success.
type MarkReadResult struct {
	MarkedRead bool `json:"marked_read"`
}

// AdminAnnouncementQuery pages and filters the admin announcement listing.
// Page is 1-based; an empty Keyword matches every title.
type AdminAnnouncementQuery struct {
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Status   string `json:"status,omitempty"`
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
	Title           string `json:"title"`
	Content         string `json:"content"`
	ImageResourceID string `json:"image_resource_id"`
	Level           string `json:"level"`
	Pinned          bool   `json:"pinned"`
}

// UpdateAnnouncementInput is the administrator's partial update. A nil string
// or bool pointer leaves the field unchanged. ExpectedRevision must match the
// stored revision; a stale value is rejected with ErrRevisionConflict.
type UpdateAnnouncementInput struct {
	Title            *string `json:"title"`
	Content          *string `json:"content"`
	ImageResourceID  *string `json:"image_resource_id"`
	Level            *string `json:"level"`
	Pinned           *bool   `json:"pinned"`
	ExpectedRevision int64   `json:"expected_revision"`
}

// CloseAnnouncementInput is the administrator's close request payload.
type CloseAnnouncementInput struct {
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
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Status   string `json:"status,omitempty"`
}

// AdminBannerPage is one admin banner page.
type AdminBannerPage struct {
	Items    []BannerAnnouncement `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// ActiveBannerList is the public active banner list.
type ActiveBannerList struct {
	Items []BannerAnnouncement `json:"items"`
}

// CreateBannerInput is the administrator's banner creation payload.
type CreateBannerInput struct {
	Title      string           `json:"title"`
	TitleRuns  []BannerTitleRun `json:"title_runs"`
	NoticeType string           `json:"notice_type"`
	Link       string           `json:"link"`
	Status     string           `json:"status"`
	SortOrder  int              `json:"sort_order"`
	StartsAt   *time.Time       `json:"starts_at"`
	EndsAt     *time.Time       `json:"ends_at"`
}

// UpdateBannerInput is the administrator's partial banner update. A nil pointer
// leaves the field unchanged. ExpectedRevision must match the stored revision;
// a stale value is rejected with ErrRevisionConflict.
type UpdateBannerInput struct {
	Title            *string          `json:"title"`
	TitleRuns        []BannerTitleRun `json:"title_runs"`
	NoticeType       *string          `json:"notice_type"`
	Link             *string          `json:"link"`
	Status           *string          `json:"status"`
	SortOrder        *int             `json:"sort_order"`
	StartsAt         *time.Time       `json:"starts_at"`
	EndsAt           *time.Time       `json:"ends_at"`
	ExpectedRevision int64            `json:"expected_revision"`
}

// DeleteBannerResult is the banner deletion receipt: deleted is true on success.
type DeleteBannerResult struct {
	Deleted bool `json:"deleted"`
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
