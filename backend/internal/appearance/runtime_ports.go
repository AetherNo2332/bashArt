package appearance

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"reflect"
	"sync"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

var ErrRecordNotFound = errors.New("appearance record not found")
var ErrRuntimeUnavailable = errors.New("appearance runtime unavailable")

type SettingStore interface {
	SystemSetting(string) (*model.SystemSetting, error)
	SaveSystemSetting(*model.SystemSetting) error
	SaveSystemSettings(...*model.SystemSetting) error
	DeleteSystemSetting(string) error
}
type ResourceLookup interface {
	Resource(string) (*model.Resource, error)
}
type MediaPort interface {
	UploadResource(string, *multipart.FileHeader, string, int, int, int64, ...string) (*model.Resource, error)
	UploadLocalResource(string, *multipart.FileHeader, string, int, int, int64, ...string) (*model.Resource, error)
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	OpenStoredResourceRange(string, *model.Resource, string) (*assets.ResourceStream, error)
	PrepareStoredResourceDelivery(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}
type AdminPort interface {
	RequireAdmin(*model.User) error
	AppendAdminAuditRaw(*model.User, string, string, string, string, json.RawMessage) error
}
type Store interface {
	SettingStore
	ResourceLookup
}
type Dependencies struct {
	Store   Store
	Media   MediaPort
	Admin   AdminPort
	Locker  sync.Locker
	DataDir string
}
type Service struct {
	repo      Store
	media     MediaPort
	admin     AdminPort
	storageMu sync.Locker
	dataDir   string
}
type DrawingService struct {
	repo  SettingStore
	admin AdminPort
}

func New(deps Dependencies) (*Service, error) {
	if isNil(deps.Store) || isNil(deps.Media) || isNil(deps.Admin) || isNil(deps.Locker) {
		return nil, ErrRuntimeUnavailable
	}
	return &Service{repo: deps.Store, media: deps.Media, admin: deps.Admin, storageMu: deps.Locker, dataDir: deps.DataDir}, nil
}
func NewDrawing(store SettingStore, admin AdminPort) (*DrawingService, error) {
	if isNil(store) || isNil(admin) {
		return nil, ErrRuntimeUnavailable
	}
	return &DrawingService{repo: store, admin: admin}, nil
}
func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func (s *Service) available() bool {
	return s != nil && !isNil(s.repo) && !isNil(s.media) && !isNil(s.admin) && !isNil(s.storageMu)
}
func (s *Service) requireAdmin(actor *model.User) error {
	if !s.available() {
		return ErrRuntimeUnavailable
	}
	return s.admin.RequireAdmin(actor)
}
func (s *DrawingService) requireAdmin(actor *model.User) error {
	if s == nil || isNil(s.repo) || isNil(s.admin) {
		return ErrRuntimeUnavailable
	}
	return s.admin.RequireAdmin(actor)
}
func (s *Service) appendAppearanceAudit(actor *model.User, action, summary string, before, after AppearanceSetting) error {
	raw, err := json.Marshal(struct {
		Before AppearanceSetting `json:"before"`
		After  AppearanceSetting `json:"after"`
	}{before, after})
	if err != nil {
		return err
	}
	return s.admin.AppendAdminAuditRaw(actor, action, "system_setting", appearanceSettingKey, summary, raw)
}
func (s *DrawingService) appendDrawingAudit(actor *model.User, before, after DrawingEngineSetting) error {
	raw, err := json.Marshal(struct {
		Before drawingAuditValue `json:"before"`
		After  drawingAuditValue `json:"after"`
	}{drawingEngineAuditValue(before), drawingEngineAuditValue(after)})
	if err != nil {
		return err
	}
	return s.admin.AppendAdminAuditRaw(actor, "drawing_engine.update", "system_setting", drawingEngineSettingKey, "更新绘图工具配置", raw)
}
