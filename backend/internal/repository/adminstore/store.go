// Package adminstore adapts repository admin persistence to the account,
// defaults, login, recording, storage, health and system-info store ports.
// It owns the persistence error mapping so the capability packages never
// import repository or gorm.
package adminstore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/repository"
)

// Store implements the admin store ports on top of one repository handle.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

// boundaryError preserves the persistence error while exposing the domain
// sentinel through errors.Is.
type boundaryError struct{ cause, target error }

func (e boundaryError) Error() string        { return e.cause.Error() }
func (e boundaryError) Unwrap() error        { return e.cause }
func (e boundaryError) Is(target error) bool { return target == e.target }

func mapNotFound(err, domain error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return boundaryError{cause: err, target: domain}
	}
	return err
}

type boundaryPair struct{ source, target error }

func mapBoundary(err error, pairs []boundaryPair) error {
	for _, pair := range pairs {
		if errors.Is(err, pair.source) {
			return boundaryError{cause: err, target: pair.target}
		}
	}
	return err
}
