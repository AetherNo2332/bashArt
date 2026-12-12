// Package store binds platform and user storage settings to the repository.
// Encryption, location resolution and public shaping stay in settingsapp; this
// package only delegates rows and maps missing rows to settingsapp.ErrNotFound.
package store

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/websearch"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage/settingsapp"
)

// Store implements the settings and web-search store ports over the shared
// repository.
type Store struct{ repo *repository.Repository }

var _ settingsapp.Store = (*Store)(nil)
var _ websearch.Store = (*Store)(nil)

// New binds both settings ports to their repository.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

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

func (s *Store) SystemSetting(key string) (*model.SystemSetting, error) {
	v, e := s.repo.SystemSetting(key)
	return v, mapSettingsError(e)
}
func (s *Store) SaveSystemSetting(v *model.SystemSetting) error {
	return mapSettingsError(s.repo.SaveSystemSetting(v))
}
func (s *Store) LatestUserOSSSetting(id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.LatestUserOSSSetting(id)
	return v, mapSettingsError(e)
}
func (s *Store) UserOSSSettingForUser(user, id string) (*model.UserOSSSetting, error) {
	v, e := s.repo.UserOSSSettingForUser(user, id)
	return v, mapSettingsError(e)
}
func (s *Store) CreateUserOSSSetting(v *model.UserOSSSetting) error {
	return mapSettingsError(s.repo.CreateUserOSSSetting(v))
}

// ActivateStorageLocation keeps the repository transaction; this layer must not
// wrap it in a second transaction.
func (s *Store) ActivateStorageLocation(scope, owner, id string, enabled bool) error {
	return mapSettingsError(s.repo.ActivateStorageLocation(scope, owner, id, enabled))
}

// SystemSettingOptional reports absence as (nil, nil); do not map it to
// ErrNotFound.
func (s *Store) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	return s.repo.SystemSettingOptional(key)
}

// SaveAgentWebSearchSetting keeps the repository compare-and-set conflict
// behavior.
func (s *Store) SaveAgentWebSearchSetting(v *model.SystemSetting, previous string) error {
	return s.repo.SaveAgentWebSearchSetting(v, previous)
}
