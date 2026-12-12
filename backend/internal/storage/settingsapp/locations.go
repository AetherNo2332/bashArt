package settingsapp

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// Locations adapts the late-bound storage application to LocationPort. Storage
// is assembled after settings, so every call resolves the application instead
// of freezing the owner at construction.
type Locations struct{ storage func() *storage.Application }

var _ LocationPort = Locations{}

// NewLocations binds the late storage application resolver.
func NewLocations(resolve func() *storage.Application) Locations {
	return Locations{storage: resolve}
}

func (p Locations) app() *storage.Application {
	if p.storage == nil {
		return nil
	}
	return p.storage()
}

func (p Locations) RequireTestedS3Location(scope, owner string, value storage.Settings) (*model.StorageLocation, error) {
	app := p.app()
	if app == nil {
		return nil, storage.ErrUnavailable
	}
	return app.RequireTestedS3Location(scope, owner, value)
}

func (p Locations) LocationPublicInfo(scope, owner, id string) (storage.LocationPublicInfo, error) {
	app := p.app()
	if app == nil {
		return storage.LocationPublicInfo{}, storage.ErrUnavailable
	}
	return app.LocationPublicInfo(scope, owner, id)
}
