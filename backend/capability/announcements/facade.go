package announcements

import "bashart/backend/capability/announcements/api"

// Facade aliases the capability's public types and vocabulary. The capability
// root exposes only this file; assembly and other capabilities depend on the
// api contract, never on the subpackage or store packages.

type (
	Announcement            = api.Announcement
	AnnouncementFeedItem    = api.AnnouncementFeedItem
	AnnouncementFeed        = api.AnnouncementFeed
	AdminAnnouncementQuery  = api.AdminAnnouncementQuery
	AdminAnnouncementPage   = api.AdminAnnouncementPage
	CreateAnnouncementInput  = api.CreateAnnouncementInput
	UpdateAnnouncementInput  = api.UpdateAnnouncementInput
	BannerTitleRun          = api.BannerTitleRun
	BannerAnnouncement       = api.BannerAnnouncement
	AdminBannerQuery        = api.AdminBannerQuery
	AdminBannerPage          = api.AdminBannerPage
	CreateBannerInput        = api.CreateBannerInput
	UpdateBannerInput        = api.UpdateBannerInput
	ImageResource            = api.ImageResource
	ImageReference           = api.ImageReference
)

// Announcement level vocabulary.
const (
	LevelInfo     = api.LevelInfo
	LevelSuccess  = api.LevelSuccess
	LevelWarning  = api.LevelWarning
	LevelCritical = api.LevelCritical
)

// Announcement lifecycle vocabulary.
const (
	StatusActive = api.StatusActive
	StatusClosed = api.StatusClosed
)

// Banner notice-type vocabulary.
const (
	NoticeNotice   = api.NoticeNotice
	NoticeActivity = api.NoticeActivity
	NoticeUpdate   = api.NoticeUpdate
	NoticeWarning  = api.NoticeWarning
)

// Banner lifecycle vocabulary.
const (
	BannerActive   = api.BannerActive
	BannerInactive = api.BannerInactive
)
