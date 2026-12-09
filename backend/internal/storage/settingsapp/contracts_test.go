package settingsapp

import (
	"errors"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type constructorTestStore struct{ Store }
type constructorTestSecrets struct{}

func (constructorTestSecrets) EncryptSettingSecret(v string) (string, error) { return v, nil }
func (constructorTestSecrets) DecryptSettingSecret(v string) (string, error) { return v, nil }

type constructorTestLocations struct{}

func (constructorTestLocations) RequireTestedS3Location(string, string, storage.Settings) (*model.StorageLocation, error) {
	return nil, errors.New("not used during construction")
}
func (constructorTestLocations) LocationPublicInfo(string, string, string) (storage.LocationPublicInfo, error) {
	return storage.LocationPublicInfo{}, errors.New("not used during construction")
}

func TestSettingsConstructorRejectsTypedNilDependencies(t *testing.T) {
	deps := Deps{Secrets: constructorTestSecrets{}, Locations: constructorTestLocations{}, RequireAdmin: func(*model.User) error { return nil }, NewID: func() string { return "id" }}
	var store *constructorTestStore
	if _, err := New(store, deps); err == nil {
		t.Fatal("accepted typed nil store")
	}
	live := &constructorTestStore{}
	var secrets *constructorTestSecrets
	deps.Secrets = secrets
	if _, err := New(live, deps); err == nil {
		t.Fatal("accepted typed nil secrets")
	}
	deps.Secrets = constructorTestSecrets{}
	var locations *constructorTestLocations
	deps.Locations = locations
	if _, err := New(live, deps); err == nil {
		t.Fatal("accepted typed nil locations")
	}
	var service *Service
	if _, err := service.AdminOSSSetting(nil); err == nil {
		t.Fatal("missing service accepted")
	}
}
