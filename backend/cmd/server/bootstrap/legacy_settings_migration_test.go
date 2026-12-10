package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
)

func injectSettingsMigrationTestRuntime(t *testing.T, svc *Host) {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("settings test requires a repository")
	}
	if svc.SettingsSecrets != nil && svc.OSSSettings != nil && svc.AgentSearchSettings != nil {
		return
	}
	if svc.dataDir == "" {
		svc.dataDir = t.TempDir()
	}
	secrets, err := secret.New(svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store := &settingsMigrationTestStore{repo: svc.repo}
	oss, err := settingsapp.New(store, settingsapp.Deps{Secrets: secrets, Locations: settingsMigrationTestLocations{svc: svc}, RequireAdmin: svc.RequireAdmin, NewID: kernel.NewID})
	if err != nil {
		t.Fatal(err)
	}
	search, err := websearch.New(store, secrets, svc.RequireAdmin)
	if err != nil {
		t.Fatal(err)
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = secrets, oss, search
}

type settingsMigrationTestStore struct{ repo *repository.Repository }

var _ settingsapp.Store = (*settingsMigrationTestStore)(nil)
var _ websearch.Store = (*settingsMigrationTestStore)(nil)

// Preserve original text, Is/As traversal, and a single errors.Unwrap chain.
type settingsMigrationTestError struct{ cause error }

func (e settingsMigrationTestError) Error() string        { return e.cause.Error() }
func (e settingsMigrationTestError) Unwrap() error        { return e.cause }
func (e settingsMigrationTestError) Is(target error) bool { return target == settingsapp.ErrNotFound }
func mapSettingsMigrationTestError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return settingsMigrationTestError{cause: err}
	}
	return err
}
func (s *settingsMigrationTestStore) SystemSetting(key string) (*model.SystemSetting, error) {
	v, e := s.repo.SystemSetting(key)
	return v, mapSettingsMigrationTestError(e)
}
func (s *settingsMigrationTestStore) SaveSystemSetting(v *model.SystemSetting) error {
	return mapSettingsMigrationTestError(s.repo.SaveSystemSetting(v))
}
func (s *settingsMigrationTestStore) LatestUserOSSSetting(id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.LatestUserOSSSetting(id)
	return v, mapSettingsMigrationTestError(e)
}
func (s *settingsMigrationTestStore) UserOSSSettingForUser(user, id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.UserOSSSettingForUser(user, id)
	return v, mapSettingsMigrationTestError(e)
}
func (s *settingsMigrationTestStore) CreateUserOSSSetting(v *model.UserOSSSetting) error {
	return mapSettingsMigrationTestError(s.repo.CreateUserOSSSetting(v))
}
func (s *settingsMigrationTestStore) ActivateStorageLocation(scope, owner, id string, enabled bool) error {
	return mapSettingsMigrationTestError(s.repo.ActivateStorageLocation(scope, owner, id, enabled))
}
func (s *settingsMigrationTestStore) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	return s.repo.SystemSettingOptional(key)
}
func (s *settingsMigrationTestStore) SaveAgentWebSearchSetting(v *model.SystemSetting, previous string) error {
	return s.repo.SaveAgentWebSearchSetting(v, previous)
}

type settingsMigrationTestLocations struct{ svc *Host }

var _ settingsapp.LocationPort = settingsMigrationTestLocations{}

func (p settingsMigrationTestLocations) RequireTestedS3Location(scope, owner string, value storage.Settings) (*model.StorageLocation, error) {
	if p.svc == nil || p.svc.StorageApplication == nil {
		return nil, storage.ErrUnavailable
	}
	return p.svc.StorageApplication.RequireTestedS3Location(scope, owner, value)
}
func (p settingsMigrationTestLocations) LocationPublicInfo(scope, owner, id string) (storage.LocationPublicInfo, error) {
	if p.svc == nil || p.svc.StorageApplication == nil {
		return storage.LocationPublicInfo{}, storage.ErrUnavailable
	}
	return p.svc.StorageApplication.LocationPublicInfo(scope, owner, id)
}

func TestSettingsConsumersRejectMissingSecretHost(t *testing.T) {
	for _, host := range []interface {
		EncryptSecret(string) (string, error)
		DecryptSecret(string) (string, error)
	}{legacyAuthHost{}, legacyFixtureStep15CanvasHost{}} {
		if value, err := host.EncryptSecret("private-key"); err == nil || value != "" {
			t.Fatal("missing host returned unprotected secret")
		}
		if value, err := host.DecryptSecret("private-key"); err == nil || value != "" {
			t.Fatal("missing host returned plaintext")
		}
	}
	if key, err := (legacyAuthHost{}).SettingsEncryptionKey(); err == nil || key != nil {
		t.Fatal("missing auth host returned key success")
	}
}
