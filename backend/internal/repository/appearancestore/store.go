// Package appearancestore adapts repository settings and resource persistence
// to the appearance store port. It owns the record-not-found mapping so the
// capability package never imports repository or gorm.
package appearancestore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements appearance.Store on top of one repository handle. The handle
// may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ appearance.Store = Store{}

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) Store {
	return Store{Repository: repo}
}

type appearanceMappedError struct{ cause error }

func (e appearanceMappedError) Error() string { return e.cause.Error() }
func (e appearanceMappedError) Unwrap() error { return e.cause }
func (e appearanceMappedError) Is(target error) bool {
	return target == appearance.ErrRecordNotFound
}

func appearanceError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return appearanceMappedError{cause: err}
	}
	return err
}

func (s Store) SystemSetting(key string) (*model.SystemSetting, error) {
	value, err := s.Repository.SystemSetting(key)
	return value, appearanceError(err)
}

func (s Store) Resource(id string) (*model.Resource, error) {
	value, err := s.Repository.Resource(id)
	return value, appearanceError(err)
}
