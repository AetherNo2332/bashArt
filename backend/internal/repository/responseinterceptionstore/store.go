// Package responseinterceptionstore adapts repository system-setting
// persistence to the response interception store port. Missing rows are
// reported as (nil, nil) so the capability package stays unaware of gorm.
package responseinterceptionstore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/responseinterception"
	"yingce/backend/internal/repository"
)

// Store implements responseinterception.Store on top of one repository handle.
type Store struct{ repo *repository.Repository }

var _ responseinterception.Store = Store{}

// New returns a store over repo. A nil repository keeps the port wired but
// unavailable, matching the previous bootstrap behavior.
func New(repo *repository.Repository) Store { return Store{repo: repo} }

func (s Store) Load() (*responseinterception.Record, error) {
	if s.repo == nil {
		return nil, kernel.NewAppError(503, responseinterception.UnavailableMessage)
	}
	row, err := s.repo.SystemSetting(responseinterception.SettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &responseinterception.Record{ValueJSON: row.ValueJSON, UpdatedBy: row.UpdatedBy, CreatedAt: row.CreatedAt}, nil
}

func (s Store) Save(value responseinterception.Record) error {
	if s.repo == nil {
		return kernel.NewAppError(503, responseinterception.UnavailableMessage)
	}
	return s.repo.SaveSystemSetting(&model.SystemSetting{
		Key: responseinterception.SettingKey, ValueJSON: value.ValueJSON,
		UpdatedBy: value.UpdatedBy, CreatedAt: value.CreatedAt,
	})
}
