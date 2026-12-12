package websearch

import (
	"testing"
	"yingce/backend/internal/model"
)

type constructorTestStore struct{ Store }
type constructorTestSecrets struct{}

func (constructorTestSecrets) EncryptSettingSecret(v string) (string, error) { return v, nil }

func TestSearchConstructorRejectsTypedNilDependencies(t *testing.T) {
	admin := func(*model.User) error { return nil }
	var store *constructorTestStore
	if _, err := New(store, constructorTestSecrets{}, admin); err == nil {
		t.Fatal("accepted typed nil store")
	}
	var secrets *constructorTestSecrets
	if _, err := New(&constructorTestStore{}, secrets, admin); err == nil {
		t.Fatal("accepted typed nil secrets")
	}
	if _, err := New(&constructorTestStore{}, constructorTestSecrets{}, nil); err == nil {
		t.Fatal("accepted missing authorization")
	}
	var service *Service
	if _, err := service.Enabled(); err == nil {
		t.Fatal("missing service accepted")
	}
}
