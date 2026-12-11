// Package supportstore adapts repository product-support persistence to the
// announcement, feedback and referral store ports. It owns the persistence
// error mapping so the capability packages never import repository or gorm.
package supportstore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
)

// Store implements the three product-support store ports on top of one
// repository handle. The handle may be root or transaction scoped; callers own
// that choice.
type Store struct{ *repository.Repository }

var _ announcement.Store = (*Store)(nil)
var _ feedback.Store = (*Store)(nil)
var _ referral.Store = (*Store)(nil)

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

// mappedError preserves the original text and complete cause chain, while
// exposing the domain sentinel through the standard multi-error traversal.
type mappedError struct {
	cause  error
	domain error
}

func (e mappedError) Error() string   { return e.cause.Error() }
func (e mappedError) Unwrap() []error { return []error{e.cause, e.domain} }

func mapError(cause, domain error) error {
	return mappedError{cause: cause, domain: domain}
}

// MapAnnouncementError exposes announcement sentinels without hiding the
// persistence error that caused them.
func MapAnnouncementError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return mapError(err, announcement.ErrNotFound)
	case errors.Is(err, repository.ErrAnnouncementImageDraftUnavailable):
		return mapError(err, announcement.ErrImageDraftUnavailable)
	case errors.Is(err, repository.ErrAnnouncementImageReferenced):
		return mapError(err, announcement.ErrImageReferenced)
	default:
		return err
	}
}

// MapReferralError exposes referral sentinels without hiding the persistence
// error that caused them.
func MapReferralError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return mapError(err, referral.ErrNotFound)
	case errors.Is(err, repository.ErrReferralCodeTaken):
		return mapError(err, referral.ErrCodeTaken)
	default:
		return err
	}
}
