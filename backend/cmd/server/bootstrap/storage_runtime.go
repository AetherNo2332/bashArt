package bootstrap

import (
	"time"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	storagestore "yingce/backend/internal/storage/store"
)

type storageRuntimePolicy struct{ svc *Host }

func (p storageRuntimePolicy) StoragePolicy() (storage.Policy, error) {
	value, err := p.svc.Platform().RuntimePolicy()
	if err != nil {
		return storage.Policy{}, err
	}
	return storage.Policy{ResourceUploadMB: value.Resource.ResourceUploadMB, GeneratedFileMB: value.Resource.GeneratedFileMB, DailyUploadMB: value.Resource.DailyUploadMB, StoredFileGB: value.Resource.StoredFileGB,
		Runtime: storage.RuntimePolicy{TransferTimeout: time.Duration(value.Storage.TransferTimeoutSeconds) * time.Second, AccessURLTTL: time.Duration(value.Storage.AccessURLTTLSeconds) * time.Second, ProviderAccessURLTTL: time.Duration(value.Storage.ProviderAccessURLTTLSeconds) * time.Second, MaxBufferedUploadSize: value.Storage.NonSeekableBufferMB * 1024 * 1024, ErrorBodyLimit: value.Storage.ErrorBodyKB * 1024}}, nil
}

func newStorageRuntime(repo *repository.Repository, svc *Host) (*storage.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil {
		return nil, storage.ErrUnavailable
	}
	reservations := svc.StorageReservations()
	if storage.NilPort(reservations) {
		return nil, storage.ErrUnavailable
	}
	store := storagestore.New(repo)
	return storage.NewApplication(storage.ApplicationDeps{Quota: store, Grants: store, Uploads: store, Locations: store,
		Policy: storageRuntimePolicy{svc: svc}, Shared: reservations, Settings: svc, Audit: channeladmin.New(repo, channeladmin.Deps{}), Admin: svc})
}
