package store

import (
	"errors"

	"gorm.io/gorm"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/repository"
)

type repositoryError struct{ cause, semantic error }

func (e repositoryError) Error() string { return e.cause.Error() }
func (e repositoryError) Unwrap() error { return e.cause }
func (e repositoryError) Is(target error) bool {
	return target == e.semantic || errors.Is(e.cause, target)
}

// Error maps persistence failures onto the creation platform's semantic errors
// while keeping the original cause for diagnostics and repository checks.
func Error(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, cpapp.ErrRunNotFound},
		{repository.ErrCreationConflict, cpapp.ErrCreationConflict},
		{repository.ErrInsufficientCredits, cpapp.ErrInsufficientCredits},
		{repository.ErrActiveTaskLimit, cpapp.ErrActiveTaskLimit},
		{repository.ErrLogicalModelUnavailable, cpapp.ErrLogicalModelUnavailable},
		{repository.ErrBillingChargeLimit, cpapp.ErrBillingChargeLimit},
	} {
		if errors.Is(err, pair[0]) {
			return repositoryError{err, pair[1]}
		}
	}
	return err
}
