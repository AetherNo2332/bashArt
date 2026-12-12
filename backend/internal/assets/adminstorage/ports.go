package adminstorage

import (
	"errors"
	"reflect"
	"sync"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("admin resource not found")
var ErrAdminResourceDeleteChanged = errors.New("admin resource delete changed")
var ErrAdminResourceStillReferenced = errors.New("admin resource still referenced")
var ErrCanvasHistoryResourceReferenced = errors.New("canvas history resource referenced")
var ErrUnavailable = kernel.NewAppError(503, "存储管理服务未配置")

type ResourceReferencesGroup struct {
	ResourceID string
	References []AdminResourceReferenceView
}
type Store interface {
	AdminResources(AdminResourceFilter) ([]model.Resource, int64, error)
	UsersByIDs([]string) ([]model.User, error)
	Resource(string) (*model.Resource, error)
	ResourceStorageSummary() (ResourceStorageSummary, error)
	ResourceKindStats() ([]ResourceKindStat, error)
	ResourceProviderStats() ([]ResourceProviderStat, error)
	ResourceOffloadSummary() (ResourceOffloadSummary, error)
	AdminResourcesByIDs([]string) ([]model.Resource, error)
	ResourceReferenceSnapshot(string, string, []string) (ResourceReferenceSnapshot, error)
	AnnouncementResourceReferences([]string) ([]ResourceDirectReference, error)
	ResourceStorageReferenceCount(*model.Resource, []string) (int64, error)
	DeleteAdminResources([]model.Resource, []model.ResourceDeletionJob, []model.AdminAuditEvent) error
}
type MediaPort interface {
	OpenStoredResourceRange(string, *model.Resource, string) (*assets.ResourceStream, error)
	PrepareStoredResourceDelivery(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}
type Options struct {
	Store                Store
	Locker               sync.Locker
	Media                MediaPort
	AppearanceReferences func([]string) []ResourceReferencesGroup
	KickDeletionJobs     func(int)
}
type Service struct {
	repo Store
	deps Options
}

func New(deps Options) (*Service, error) {
	s := &Service{repo: deps.Store, deps: deps}
	return s, s.ready()
}
func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func (s *Service) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, p := range []any{s.repo, s.deps.Locker, s.deps.Media, s.deps.AppearanceReferences, s.deps.KickDeletionJobs} {
		if nilPort(p) {
			return ErrUnavailable
		}
	}
	return nil
}
func (s *Service) authorize(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func normalizePage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}
