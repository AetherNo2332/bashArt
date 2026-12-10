package feedback

import (
	"mime/multipart"
	"reflect"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type FeedbackFilter struct {
	Type     string
	Status   string
	Keyword  string
	Archived *bool
	Page     int
	Limit    int
}
type Store interface {
	CreateFeedback(*model.UserFeedback) error
	ListFeedbacksByUser(string) ([]model.UserFeedback, error)
	GetFeedback(string) (*model.UserFeedback, error)
	ListAllFeedbacks(FeedbackFilter) ([]model.UserFeedback, int64, error)
	UpdateFeedback(*model.UserFeedback) error
	DeleteFeedback(string) error
}
type Uploader interface {
	UploadFeedbackResource(string, *multipart.FileHeader, string) (*model.Resource, error)
}
type Service struct {
	store    Store
	uploader Uploader
}

func New(store Store, uploader Uploader) *Service {
	if missingDependency(store) {
		store = nil
	}
	if missingDependency(uploader) {
		uploader = nil
	}
	return &Service{store: store, uploader: uploader}
}
func (s *Service) ready() error {
	if s == nil || missingDependency(s.store) {
		return kernel.NewAppError(503, "反馈服务不可用")
	}
	return nil
}
func (s *Service) requireAdmin(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func (s *Service) upload(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
	if s == nil || missingDependency(s.uploader) {
		return nil, kernel.NewAppError(503, "反馈附件上传不可用")
	}
	return s.uploader.UploadFeedbackResource(userID, header, kind)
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
