// Package store binds storage quota, grant, upload and location state to the
// shared repository. Capacity decisions, reservation sequencing and public
// shaping stay in storage; this package only delegates rows and maps the
// repository sentinels storage expects.
package store

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

// Store preserves the repository's atomic reservation and accounting writes.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ storage.QuotaStore = (*Store)(nil)
var _ storage.GrantStore = (*Store)(nil)
var _ storage.UploadStore = (*Store)(nil)
var _ storage.LocationStore = (*Store)(nil)

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

type mappedError struct {
	cause  error
	target error
}

func (e *mappedError) Error() string        { return e.cause.Error() }
func (e *mappedError) Unwrap() error        { return e.cause }
func (e *mappedError) Is(target error) bool { return target == e.target }

// MapError keeps the original text, the single unwrap hop and the mapping
// order. The order decides which sentinel the wrapper reports when a cause
// matches more than one table entry.
func MapError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, storage.ErrNotFound},
		{repository.ErrStorageGrantNotFound, storage.ErrStorageGrantNotFound},
		{repository.ErrUploadSessionLimit, storage.ErrUploadSessionLimit},
		{repository.ErrUploadStorageLimit, storage.ErrUploadStorageLimit},
		{repository.ErrDailyUploadLimitExceeded, storage.ErrDailyUploadLimitExceeded},
		{repository.ErrUploadReservationExpired, storage.ErrUploadReservationExpired},
	} {
		if errors.Is(err, pair[0]) {
			return &mappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

func (s *Store) UserStorageState(id string) (*storage.AccountStorageState, error) {
	v, e := s.Repository.UserStorageState(id)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *Store) MarkStorageOverLimit(id string, now time.Time) (*storage.AccountStorageState, error) {
	v, e := s.Repository.MarkUserStorageOverLimit(id, now)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *Store) ClearStorageOverLimit(id string, now time.Time) error {
	return s.Repository.ClearUserStorageOverLimit(id, now)
}
func (s *Store) RevokeUserStorageGrant(id, actor, reason string, now time.Time) (*model.UserStorageGrant, error) {
	v, e := s.Repository.RevokeUserStorageGrant(id, actor, reason, now)
	return v, MapError(e)
}
func (s *Store) StorageLocation(id string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocation(id)
	return v, MapError(e)
}
func (s *Store) StorageLocationByDigest(scope, owner, provider, digest string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocationByDigest(scope, owner, provider, digest)
	return v, MapError(e)
}
func (s *Store) ReserveDailyUpload(id, day string, n, limit int64) error {
	return MapError(s.Repository.ReserveDailyUpload(id, day, n, limit))
}
func (s *Store) ReserveUploadSession(row *model.UploadReservation, daily, stored int64, max int) error {
	return MapError(s.Repository.ReserveUploadSession(row, daily, stored, max))
}
func (s *Store) SaveResourceWithinStorageLimit(row *model.Resource, stored, daily int64, reservation string) error {
	return MapError(s.Repository.SaveResourceWithinStorageLimit(row, stored, daily, reservation))
}
