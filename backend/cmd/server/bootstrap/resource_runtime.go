package bootstrap

import (
	"yingce/backend/internal/assets/resource"
	resourceadapters "yingce/backend/internal/assets/resource/adapters"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	resourcestore "yingce/backend/internal/repository/resourcestore"
	"yingce/backend/internal/storage"
)

var _ resource.PolicyReader = resourcePolicy{}

type resourcePolicy struct{ host *Host }

func (p resourcePolicy) ResourcePolicy() (resource.Policy, error) {
	row, err := p.host.Platform().RuntimePolicy()
	if err != nil {
		return resource.Policy{}, err
	}
	return resource.Policy{ResourceUploadMB: row.Resource.ResourceUploadMB, GeneratedFileMB: row.Resource.GeneratedFileMB, RecycleBinRetentionDays: row.Resource.RecycleBinRetentionDays}, nil
}

func newResourceRuntime(repo *repository.Repository, svc *Host, dataDir string) (*resource.Service, error) {
	if svc == nil || repo == nil || svc.Platform() == nil || svc.StorageApplication == nil || svc.AnnouncementSupport == nil || svc.CanvasService == nil {
		return nil, resource.ErrUnavailable
	}
	store := resourcestore.New(repo, svc.StorageApplication)
	settings := resourceadapters.NewSettings(resourceadapters.SettingsDependencies{
		Store:   store,
		System:  func() (storage.Settings, error) { return svc.ReadPlatformStorageSetting() },
		Decrypt: func(value *storage.Settings) (bool, error) { return svc.DecryptStorageSetting(value) },
		Location: func(id string) (storage.Settings, error) {
			_, value, err := svc.StorageLocationValue(id)
			return value, resourcestore.MapError(err)
		},
	})
	runtime, err := resource.New(resource.Dependencies{
		Store: store, Settings: settings, Quota: resourceadapters.NewQuota(svc), Policy: resourcePolicy{host: svc},
		Locker: svc.ResourceStorageLocker(), Worker: svc.Process.Worker(), DataDir: dataDir, WorkerID: svc.Process.Identity(),
		SigningKey: svc.SettingsEncryptionKey, RuntimeSetting: svc.StorageSettingWithRuntimePolicy, OpenPlayback: svc.OpenResourcePlaybackRange,
		StartPlayback: svc.MaybeStartPlaybackTranscode, Activity: svc.RecordResourceActivity, AppearanceReferences: svc.ResourceAppearanceReferences,
		CleanupAnnouncementDrafts: svc.AnnouncementSupport.CleanupStaleAnnouncementImageDrafts, DeleteArchivedAsset: svc.CanvasService.DeleteUserAsset,
		RecordStorageResult: func(key string, err error) {
			if svc.GeneratedMediaFallback != nil {
				svc.GeneratedMediaFallback.RecordResourceStorageResult(key, err)
			}
		},
		LogAPICall: func(log model.ApiCallLog) error {
			if svc.APICallRecording == nil {
				return resource.ErrUnavailable
			}
			return svc.APICallRecording.LogAPICall(log)
		},
		PutObjectContext: storage.PutOSSObjectContext, GetOriginObjectRange: storage.GetOriginObjectRange,
	})
	if err != nil {
		return nil, err
	}
	svc.ResourceWriterForStore = func(tx *repository.Repository) (*resource.Service, error) {
		if tx == nil {
			return nil, resource.ErrUnavailable
		}
		return runtime.WithStore(resourcestore.New(tx, svc.StorageApplication))
	}
	return runtime, nil
}
