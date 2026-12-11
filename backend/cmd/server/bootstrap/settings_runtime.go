package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
)

type settingsRuntime struct {
	Secrets *secret.Service
	OSS     *settingsapp.Service
	Search  *websearch.Service
}

// Construct before storage. Location calls resolve the single injected storage
// application at invocation; constructor never calls a dependency not yet ready.
func newSettingsRuntime(repo *repository.Repository, svc *Host, dataDir string) (*settingsRuntime, error) {
	if repo == nil || svc == nil {
		return nil, settingsapp.ErrUnavailable
	}
	secrets, err := secret.New(dataDir)
	if err != nil {
		return nil, err
	}
	store := &settingsStore{repo: repo}
	oss, err := settingsapp.New(store, settingsapp.Deps{Secrets: secrets, Locations: settingsLocations{storage: func() *storage.Application { return svc.StorageApplication }}, RequireAdmin: svc.RequireAdmin, NewID: kernel.NewID})
	if err != nil {
		return nil, err
	}
	search, err := websearch.New(store, secrets, svc.RequireAdmin)
	if err != nil {
		return nil, err
	}
	return &settingsRuntime{Secrets: secrets, OSS: oss, Search: search}, nil
}

type settingsStore struct{ repo *repository.Repository }

var _ settingsapp.Store = (*settingsStore)(nil)
var _ websearch.Store = (*settingsStore)(nil)

// Preserve original text, Is/As traversal, and a single errors.Unwrap chain.
type settingsError struct{ cause error }

func (e settingsError) Error() string        { return e.cause.Error() }
func (e settingsError) Unwrap() error        { return e.cause }
func (e settingsError) Is(target error) bool { return target == settingsapp.ErrNotFound }
func mapSettingsError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return settingsError{cause: err}
	}
	return err
}
func (s *settingsStore) SystemSetting(key string) (*model.SystemSetting, error) {
	v, e := s.repo.SystemSetting(key)
	return v, mapSettingsError(e)
}
func (s *settingsStore) SaveSystemSetting(v *model.SystemSetting) error {
	return mapSettingsError(s.repo.SaveSystemSetting(v))
}
func (s *settingsStore) LatestUserOSSSetting(id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.LatestUserOSSSetting(id)
	return v, mapSettingsError(e)
}
func (s *settingsStore) UserOSSSettingForUser(user, id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.UserOSSSettingForUser(user, id)
	return v, mapSettingsError(e)
}
func (s *settingsStore) CreateUserOSSSetting(v *model.UserOSSSetting) error {
	return mapSettingsError(s.repo.CreateUserOSSSetting(v))
}
func (s *settingsStore) ActivateStorageLocation(scope, owner, id string, enabled bool) error {
	return mapSettingsError(s.repo.ActivateStorageLocation(scope, owner, id, enabled))
}
func (s *settingsStore) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	return s.repo.SystemSettingOptional(key)
}
func (s *settingsStore) SaveAgentWebSearchSetting(v *model.SystemSetting, previous string) error {
	return s.repo.SaveAgentWebSearchSetting(v, previous)
}

type settingsLocations struct{ storage func() *storage.Application }

func (p settingsLocations) app() *storage.Application {
	if p.storage == nil {
		return nil
	}
	return p.storage()
}

var _ settingsapp.LocationPort = settingsLocations{}

func (p settingsLocations) RequireTestedS3Location(scope, owner string, value storage.Settings) (*model.StorageLocation, error) {
	app := p.app()
	if app == nil {
		return nil, storage.ErrUnavailable
	}
	return app.RequireTestedS3Location(scope, owner, value)
}
func (p settingsLocations) LocationPublicInfo(scope, owner, id string) (storage.LocationPublicInfo, error) {
	app := p.app()
	if app == nil {
		return storage.LocationPublicInfo{}, storage.ErrUnavailable
	}
	return app.LocationPublicInfo(scope, owner, id)
}
