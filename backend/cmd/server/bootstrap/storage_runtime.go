package bootstrap

import (
	"sync"
	"time"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	storagestore "yingce/backend/internal/storage/store"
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

var _ storage.SharedQuotaState = (*storageSharedState)(nil)

type storageRuntimePolicy struct{ svc *Host }

func (p storageRuntimePolicy) StoragePolicy() (storage.Policy, error) {
	value, err := p.svc.Platform().RuntimePolicy()
	if err != nil {
		return storage.Policy{}, err
	}
	return storage.Policy{ResourceUploadMB: value.Resource.ResourceUploadMB, GeneratedFileMB: value.Resource.GeneratedFileMB, DailyUploadMB: value.Resource.DailyUploadMB, StoredFileGB: value.Resource.StoredFileGB,
		Runtime: storage.RuntimePolicy{TransferTimeout: time.Duration(value.Storage.TransferTimeoutSeconds) * time.Second, AccessURLTTL: time.Duration(value.Storage.AccessURLTTLSeconds) * time.Second, ProviderAccessURLTTL: time.Duration(value.Storage.ProviderAccessURLTTLSeconds) * time.Second, MaxBufferedUploadSize: value.Storage.NonSeekableBufferMB * 1024 * 1024, ErrorBodyLimit: value.Storage.ErrorBodyKB * 1024}}, nil
}

// resource_runtime still maps upload reservation failures through this table
// and builds storageMappedError directly; keep both shims until S1-14-F owns
// the resource store.
func mapStorageError(err error) error { return storagestore.MapError(err) }

type storageMappedError struct {
	cause  error
	target error
}

func (e *storageMappedError) Error() string        { return e.cause.Error() }
func (e *storageMappedError) Unwrap() error        { return e.cause }
func (e *storageMappedError) Is(target error) bool { return target == e.target }

func newStorageRuntime(repo *repository.Repository, svc *Host) (*storage.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil {
		return nil, storage.ErrUnavailable
	}
	lock := svc.ResourceStorageLocker()
	if storage.NilPort(lock) {
		return nil, storage.ErrUnavailable
	}
	store := storagestore.New(repo)
	return storage.NewApplication(storage.ApplicationDeps{Quota: store, Grants: store, Uploads: store, Locations: store,
		Policy: storageRuntimePolicy{svc: svc}, Shared: &storageSharedState{Locker: lock, host: svc}, Settings: svc, Audit: channeladmin.New(repo, channeladmin.Deps{}), Admin: svc})
}
