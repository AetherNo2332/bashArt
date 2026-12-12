package bootstrap

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
	settingsstore "yingce/backend/internal/storage/settingsapp/store"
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
	store := settingsstore.New(repo)
	oss, err := settingsapp.New(store, settingsapp.Deps{
		Secrets:      secrets,
		Locations:    settingsapp.NewLocations(func() *storage.Application { return svc.StorageApplication }),
		RequireAdmin: svc.RequireAdmin,
		NewID:        kernel.NewID,
	})
	if err != nil {
		return nil, err
	}
	search, err := websearch.New(store, secrets, svc.RequireAdmin)
	if err != nil {
		return nil, err
	}
	return &settingsRuntime{Secrets: secrets, OSS: oss, Search: search}, nil
}
