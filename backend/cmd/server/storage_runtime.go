package main

import (
	"errors"
	"gorm.io/gorm"
	"sync"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/storage"
)

// All pending operations use the host's original lock and map. No state is copied.
type storageSharedState struct {
	sync.Locker
	host storagePendingHost
}
type storagePendingHost interface {
	PendingStorageBytes(string) int64
	AddPendingStorageBytes(string, int64)
	DecreasePendingStorageBytes(string, int64)
}

func (s *storageSharedState) PendingStorageBytes(id string) int64 {
	return s.host.PendingStorageBytes(id)
}
func (s *storageSharedState) AddPendingStorageBytes(id string, n int64) {
	s.host.AddPendingStorageBytes(id, n)
}
func (s *storageSharedState) DecreasePendingStorageBytes(id string, n int64) {
	s.host.DecreasePendingStorageBytes(id, n)
}

type storageRuntimePolicy struct{ svc *service.Service }

func (p storageRuntimePolicy) StoragePolicy() (storage.Policy, error) {
	value, err := p.svc.Platform().RuntimePolicy()
	if err != nil {
		return storage.Policy{}, err
	}
	return storage.Policy{ResourceUploadMB: value.Resource.ResourceUploadMB, GeneratedFileMB: value.Resource.GeneratedFileMB, DailyUploadMB: value.Resource.DailyUploadMB, StoredFileGB: value.Resource.StoredFileGB,
		Runtime: storage.RuntimePolicy{TransferTimeout: time.Duration(value.Storage.TransferTimeoutSeconds) * time.Second, AccessURLTTL: time.Duration(value.Storage.AccessURLTTLSeconds) * time.Second, ProviderAccessURLTTL: time.Duration(value.Storage.ProviderAccessURLTTLSeconds) * time.Second, MaxBufferedUploadSize: value.Storage.NonSeekableBufferMB * 1024 * 1024, ErrorBodyLimit: value.Storage.ErrorBodyKB * 1024}}, nil
}

type storageMappedError struct {
	cause  error
	target error
}

func (e *storageMappedError) Error() string        { return e.cause.Error() }
func (e *storageMappedError) Unwrap() error        { return e.cause }
func (e *storageMappedError) Is(target error) bool { return target == e.target }
func mapStorageError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, storage.ErrNotFound},
		{repository.ErrStorageGrantNotFound, storage.ErrStorageGrantNotFound},
		{repository.ErrUploadSessionLimit, storage.ErrUploadSessionLimit},
		{repository.ErrUploadStorageLimit, storage.ErrUploadStorageLimit},
		{repository.ErrDailyUploadLimitExceeded, storage.ErrDailyUploadLimitExceeded},
		{repository.ErrUploadReservationExpired, storage.ErrUploadReservationExpired},
	} {
		if errors.Is(err, pair[0]) {
			return &storageMappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

type storageStore struct{ *repository.Repository }

var _ storage.QuotaStore = (*storageStore)(nil)
var _ storage.GrantStore = (*storageStore)(nil)
var _ storage.UploadStore = (*storageStore)(nil)
var _ storage.LocationStore = (*storageStore)(nil)
var _ storage.SharedQuotaState = (*storageSharedState)(nil)

func (s *storageStore) UserStorageState(id string) (*storage.AccountStorageState, error) {
	v, e := s.Repository.UserStorageState(id)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *storageStore) MarkStorageOverLimit(id string, now time.Time) (*storage.AccountStorageState, error) {
	v, e := s.Repository.MarkUserStorageOverLimit(id, now)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *storageStore) ClearStorageOverLimit(id string, now time.Time) error {
	return s.Repository.ClearUserStorageOverLimit(id, now)
}
func (s *storageStore) RevokeUserStorageGrant(id, actor, reason string, now time.Time) (*model.UserStorageGrant, error) {
	v, e := s.Repository.RevokeUserStorageGrant(id, actor, reason, now)
	return v, mapStorageError(e)
}
func (s *storageStore) StorageLocation(id string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocation(id)
	return v, mapStorageError(e)
}
func (s *storageStore) StorageLocationByDigest(scope, owner, provider, digest string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocationByDigest(scope, owner, provider, digest)
	return v, mapStorageError(e)
}
func (s *storageStore) ReserveDailyUpload(id, day string, n, limit int64) error {
	return mapStorageError(s.Repository.ReserveDailyUpload(id, day, n, limit))
}
func (s *storageStore) ReserveUploadSession(row *model.UploadReservation, daily, stored int64, max int) error {
	return mapStorageError(s.Repository.ReserveUploadSession(row, daily, stored, max))
}
func (s *storageStore) SaveResourceWithinStorageLimit(row *model.Resource, stored, daily int64, reservation string) error {
	return mapStorageError(s.Repository.SaveResourceWithinStorageLimit(row, stored, daily, reservation))
}

func newStorageRuntime(repo *repository.Repository, svc *service.Service) (*storage.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil {
		return nil, storage.ErrUnavailable
	}
	lock := svc.ResourceStorageLocker()
	if storage.NilPort(lock) {
		return nil, storage.ErrUnavailable
	}
	store := &storageStore{Repository: repo}
	return storage.NewApplication(storage.ApplicationDeps{Quota: store, Grants: store, Uploads: store, Locations: store,
		Policy: storageRuntimePolicy{svc: svc}, Shared: &storageSharedState{Locker: lock, host: svc}, Settings: svc, Audit: channeladmin.New(repo, channeladmin.Deps{}), Admin: svc})
}
