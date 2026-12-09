package announcement

import (
	"errors"
	"mime/multipart"
	"reflect"
	"sort"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("announcement record not found")
var ErrImageDraftUnavailable = errors.New("announcement image draft unavailable")
var ErrImageReferenced = errors.New("announcement image referenced")

type ListQuery struct {
	Keyword string
	Status  string
	Type    string
	Group   string
	Page    int
	Limit   int
}
type AnnouncementStore interface {
	AdminAnnouncements(string, model.AnnouncementStatus, int, int) ([]model.Announcement, int64, error)
	AnnouncementFeed(string) ([]model.Announcement, int64, error)
	Announcement(string) (*model.Announcement, error)
	CreateAnnouncementWithImage(*model.Announcement) error
	UpdateAnnouncementWithImage(*model.Announcement, string, string, *model.Resource, *model.ResourceDeletionJob) error
	CloseAnnouncement(string, time.Time) (bool, error)
	MarkAnnouncementsRead(string, []string, time.Time) error
}
type BannerStore interface {
	ActiveBannerAnnouncements(time.Time) ([]model.BannerAnnouncement, error)
	AdminBannerAnnouncements(string, string, int, int) ([]model.BannerAnnouncement, int64, error)
	BannerAnnouncement(string) (*model.BannerAnnouncement, error)
	CreateBannerAnnouncement(*model.BannerAnnouncement) error
	UpdateBannerAnnouncement(*model.BannerAnnouncement) error
	DeleteBannerAnnouncement(string) error
}
type ImageStore interface {
	CreateAnnouncementImageDraft(*model.AnnouncementImageDraft) error
	AnnouncementImageDraftForUser(string, string) (*model.AnnouncementImageDraft, error)
	DeleteAnnouncementImageDraft(string, string) error
	StaleAnnouncementImageDrafts(time.Time, int) ([]model.AnnouncementImageDraft, error)
	DiscardAnnouncementImageDraft(string, *model.Resource, *model.ResourceDeletionJob) error
	Resource(string) (*model.Resource, error)
	ResourceForUser(string, string) (*model.Resource, error)
	DeleteResource(string, string) error
	ResourceStorageReferenceCount(*model.Resource, []string) (int64, error)
	ResourceReferenceSnapshot(string, string, []string) (assets.ReferenceSnapshot, error)
}
type Store interface {
	AnnouncementStore
	BannerStore
	ImageStore
}

// Each function is a single storage capability, rather than an application host.
type Deps struct {
	LockImages      func() (func(), error)
	Upload          func(string, *multipart.FileHeader, string) (*model.Resource, error)
	DeleteObject    func(string, *model.Resource) error
	DeletionJobs    func(*model.Resource) []model.ResourceDeletionJob
	OpenRange       func(string, *model.Resource, string) (*assets.ResourceStream, error)
	PrepareDelivery func(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}
type Service struct {
	store Store
	deps  Deps
}

func New(store Store, deps Deps) *Service {
	if missingDependency(store) {
		store = nil
	}
	return &Service{store: store, deps: deps}
}
func (s *Service) ready() error {
	if s == nil || missingDependency(s.store) {
		return kernel.NewAppError(503, "公告服务不可用")
	}
	return nil
}
func (s *Service) requireAdmin(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func (s *Service) lockImages() (func(), error) {
	if s.deps.LockImages == nil || s.deps.DeletionJobs == nil {
		return nil, kernel.NewAppError(503, "公告配图变更不可用")
	}
	release, err := s.deps.LockImages()
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, kernel.NewAppError(503, "公告配图锁不可用")
	}
	return release, nil
}
func (s *Service) upload(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
	if s.deps.Upload == nil || s.deps.DeleteObject == nil {
		return nil, kernel.NewAppError(503, "公告配图上传不可用")
	}
	return s.deps.Upload(userID, header, kind)
}
func normalizeAdminPage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}
func NoticeTypes() []string {
	values := make([]string, 0, len(bannerNoticeTypes))
	for value := range bannerNoticeTypes {
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}

// missingDependency detects a nil interface and a typed nil without calling it.
func missingDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
