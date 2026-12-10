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

type step14SettingsRuntime struct {
	Secrets *secret.Service
	OSS     *settingsapp.Service
	Search  *websearch.Service
}

// Construct before storage. Location calls resolve the single injected storage
// application at invocation; constructor never calls a dependency not yet ready.
func newSettingsRuntime(repo *repository.Repository, svc *Host, dataDir string) (*step14SettingsRuntime, error) {
	if repo == nil || svc == nil {
		return nil, settingsapp.ErrUnavailable
	}
	secrets, err := secret.New(dataDir)
	if err != nil {
		return nil, err
	}
	store := &settingsStore{repo: repo}
	oss, err := settingsapp.New(store, settingsapp.Deps{Secrets: secrets, Locations: step14SettingsLocations{storage: func() *storage.Application { return svc.StorageApplication }}, RequireAdmin: svc.RequireAdmin, NewID: kernel.NewID})
	if err != nil {
		return nil, err
	}
	search, err := websearch.New(store, secrets, svc.RequireAdmin)
	if err != nil {
		return nil, err
	}
	return &step14SettingsRuntime{Secrets: secrets, OSS: oss, Search: search}, nil
}

type settingsStore struct{ repo *repository.Repository }

var _ settingsapp.Store = (*settingsStore)(nil)
var _ websearch.Store = (*settingsStore)(nil)

// Preserve original text, Is/As traversal, and a single errors.Unwrap chain.
type step14SettingsError struct{ cause error }

func (e step14SettingsError) Error() string        { return e.cause.Error() }
func (e step14SettingsError) Unwrap() error        { return e.cause }
func (e step14SettingsError) Is(target error) bool { return target == settingsapp.ErrNotFound }
func mapStep14SettingsError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step14SettingsError{cause: err}
	}
	return err
}
func (s *settingsStore) SystemSetting(key string) (*model.SystemSetting, error) {
	v, e := s.repo.SystemSetting(key)
	return v, mapStep14SettingsError(e)
}
func (s *settingsStore) SaveSystemSetting(v *model.SystemSetting) error {
	return mapStep14SettingsError(s.repo.SaveSystemSetting(v))
}
func (s *settingsStore) LatestUserOSSSetting(id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.LatestUserOSSSetting(id)
	return v, mapStep14SettingsError(e)
}
func (s *settingsStore) UserOSSSettingForUser(user, id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.UserOSSSettingForUser(user, id)
	return v, mapStep14SettingsError(e)
}
func (s *settingsStore) CreateUserOSSSetting(v *model.UserOSSSetting) error {
	return mapStep14SettingsError(s.repo.CreateUserOSSSetting(v))
}
func (s *settingsStore) ActivateStorageLocation(scope, owner, id string, enabled bool) error {
	return mapStep14SettingsError(s.repo.ActivateStorageLocation(scope, owner, id, enabled))
}
func (s *settingsStore) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	return s.repo.SystemSettingOptional(key)
}
func (s *settingsStore) SaveAgentWebSearchSetting(v *model.SystemSetting, previous string) error {
	return s.repo.SaveAgentWebSearchSetting(v, previous)
}

type step14SettingsLocations struct{ storage func() *storage.Application }

func (p step14SettingsLocations) app() *storage.Application {
	if p.storage == nil {
		return nil
	}
	return p.storage()
}

var _ settingsapp.LocationPort = step14SettingsLocations{}

func (p step14SettingsLocations) RequireTestedS3Location(scope, owner string, value storage.Settings) (*model.StorageLocation, error) {
	app := p.app()
	if app == nil {
		return nil, storage.ErrUnavailable
	}
	return app.RequireTestedS3Location(scope, owner, value)
}
func (p step14SettingsLocations) LocationPublicInfo(scope, owner, id string) (storage.LocationPublicInfo, error) {
	app := p.app()
	if app == nil {
		return storage.LocationPublicInfo{}, storage.ErrUnavailable
	}
	return app.LocationPublicInfo(scope, owner, id)
}
