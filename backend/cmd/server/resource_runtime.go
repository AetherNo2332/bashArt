package main

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/storage"
)

// resourceStore keeps every resource write, reference read and outbox on the
// repository supplied by the caller, including task completion transactions.
type resourceStore struct {
	*repository.Repository
	host *service.Service
}

var _ resource.Store = (*resourceStore)(nil)
var _ resource.SettingsPort = resourceSettings{}
var _ resource.QuotaPort = resourceQuota{}
var _ resource.PolicyReader = resourcePolicy{}

func mapResourceError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, resource.ErrNotFound},
		{storage.ErrNotFound, resource.ErrNotFound},
		{repository.ErrCanvasHistoryResourceReferenced, resource.ErrHistoryReferenced},
	} {
		if errors.Is(err, pair[0]) {
			return &storageMappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

func newResourceStore(repo *repository.Repository, host *service.Service) *resourceStore {
	return &resourceStore{Repository: repo, host: host}
}
func (s *resourceStore) Resource(id string) (*model.Resource, error) {
	v, e := s.Repository.Resource(id)
	return v, mapResourceError(e)
}
func (s *resourceStore) ResourceForUser(userID, id string) (*model.Resource, error) {
	v, e := s.Repository.ResourceForUser(userID, id)
	return v, mapResourceError(e)
}
func (s *resourceStore) ResourceByUploadKey(userID, key string) (*model.Resource, error) {
	v, e := s.Repository.ResourceByUploadKey(userID, key)
	return v, mapResourceError(e)
}
func (s *resourceStore) SaveReady(row *model.Resource, reservation string) error {
	if s == nil || s.Repository == nil || s.host == nil || s.host.StorageApplication == nil {
		return resource.ErrUnavailable
	}
	limits, err := s.host.ResourceSaveLimits(row.UserID)
	if err != nil {
		return err
	}
	return storage.UploadReservationError(mapStorageError(s.Repository.SaveResourceWithinStorageLimit(row, limits.StoredLimit, limits.DailyLimit, reservation)))
}
func (s *resourceStore) DeleteAssetsAndResources(userID string, assetIDs, resourceIDs []string, jobs []model.ResourceDeletionJob, purge bool) error {
	return mapResourceError(s.Repository.DeleteAssetsAndResources(userID, assetIDs, resourceIDs, jobs, purge))
}
func (s *resourceStore) AssetBusinessReferences(userID, id string) ([]assets.DirectReference, error) {
	rows, err := s.Repository.AssetBusinessReferences(userID, id)
	if err != nil {
		return nil, err
	}
	return resourceDirectReferences(rows), nil
}
func resourceDirectReferences(rows []repository.ResourceDirectReference) []assets.DirectReference {
	values := make([]assets.DirectReference, 0, len(rows))
	for _, r := range rows {
		values = append(values, assets.DirectReference{ResourceID: r.ResourceID, Kind: r.Kind, ID: r.ID, Title: r.Title})
	}
	return values
}
func resourceReferenceProjection(row repository.ResourceReferenceSnapshot) assets.ReferenceSnapshot {
	value := assets.ReferenceSnapshot{Direct: resourceDirectReferences(row.Direct), Documents: make([]assets.DocumentReference, 0, len(row.Documents))}
	for _, r := range row.Documents {
		value.Documents = append(value.Documents, assets.DocumentReference{Kind: r.Kind, ID: r.ID, Title: r.Title, TaskStatus: string(r.TaskStatus), PrimaryJSON: r.PrimaryJSON, SecondaryJSON: r.SecondaryJSON})
	}
	return value
}
func (s *resourceStore) ReferenceSnapshot(userID string, assetIDs, ownedIDs []string, purge bool) (assets.ReferenceSnapshot, error) {
	var row repository.ResourceReferenceSnapshot
	var err error
	if purge {
		row, err = s.Repository.OtherAssetResourceReferences(userID, assetIDs)
		if err == nil {
			var refs []repository.ResourceDirectReference
			refs, err = s.Repository.DramaResourceReferences(userID, ownedIDs)
			row.Direct = append(row.Direct, refs...)
		}
	} else {
		row, err = s.Repository.ResourceReferenceSnapshotExcludingAssets(userID, assetIDs, ownedIDs)
	}
	if err != nil {
		return assets.ReferenceSnapshot{}, err
	}
	return resourceReferenceProjection(row), nil
}
func (s *resourceStore) ResourceReferenceSnapshot(userID, excludingID string, ids []string) (assets.ReferenceSnapshot, error) {
	row, err := s.Repository.ResourceReferenceSnapshot(userID, excludingID, ids)
	if err != nil {
		return assets.ReferenceSnapshot{}, err
	}
	return resourceReferenceProjection(row), nil
}
func (s *resourceStore) FinishResourceOffloadJob(id, owner string, status model.ResourceOffloadStatus, finish resource.FinishOffload) error {
	updates := map[string]any{}
	if finish.ErrorCode != nil {
		updates["last_error_code"] = *finish.ErrorCode
	}
	if finish.Error != nil {
		updates["last_error"] = *finish.Error
	}
	if finish.LocalPlaybackKey != nil {
		updates["local_playback_key"] = *finish.LocalPlaybackKey
	}
	if finish.LocalDeleteAfter != nil {
		updates["local_delete_after"] = finish.LocalDeleteAfter
	}
	return s.Repository.FinishResourceOffloadJob(id, owner, status, updates)
}

type resourceSettings struct {
	repo *repository.Repository
	host *service.Service
}

func (s resourceSettings) System() (storage.Settings, error) {
	return s.host.ReadPlatformStorageSetting()
}
func (s resourceSettings) User(userID string) (string, storage.Settings, error) {
	row, err := s.repo.LatestUserOSSSetting(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", storage.NormalizeSettings(storage.Settings{}), nil
	}
	if err != nil {
		return "", storage.Settings{}, err
	}
	value, err := s.UserValue(row)
	return row.ID, value, err
}
func (s resourceSettings) UserVersion(userID, id string) (storage.Settings, error) {
	row, err := s.repo.UserOSSSettingForUser(userID, id)
	if err != nil {
		return storage.Settings{}, mapResourceError(err)
	}
	return s.UserValue(row)
}
func (s resourceSettings) UserValue(row *model.UserOSSSetting) (storage.Settings, error) {
	if row == nil {
		return storage.Settings{}, resource.ErrNotFound
	}
	value := storage.Settings{Provider: "aliyun", PathPrefix: "open-ai-canvas"}
	if strings.TrimSpace(row.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
			return storage.Settings{}, errors.New("用户 OSS 配置格式无效")
		}
	}
	if _, err := s.host.DecryptStorageSetting(&value); err != nil {
		return storage.Settings{}, err
	}
	value.Enabled = row.Enabled
	return storage.NormalizeSettings(value), nil
}
func (s resourceSettings) Location(id string) (storage.Settings, error) {
	_, value, err := s.host.StorageLocationValue(id)
	return value, mapResourceError(err)
}
func (s resourceSettings) UserHistory(userID string) ([]model.UserOSSSetting, error) {
	return s.repo.UserOSSSettingsForUser(userID)
}

type resourceQuota struct{ host *service.Service }

func (q resourceQuota) ReserveUpload(id string, n int64) (string, error) {
	return q.host.ReserveUserUploadQuota(id, n)
}
func (q resourceQuota) ReserveGenerated(id string, n int64) (string, error) {
	return q.host.ReserveGeneratedResourceQuota(id, n)
}
func (q resourceQuota) ReserveRetry(id string, n int64) (string, error) {
	return q.host.ReserveRetryUploadQuota(id, n)
}
func (q resourceQuota) ReleaseUpload(id, day string, n int64) {
	q.host.ReleaseUserUploadQuota(id, day, n)
}
func (q resourceQuota) ReleaseRetry(id, day string, n int64) {
	q.host.ReleaseRetryUploadQuota(id, day, n)
}
func (q resourceQuota) CommitUpload(id string, n int64) { q.host.CommitUserUploadQuota(id, n) }
func (q resourceQuota) ReleaseChunkUploadSession(id, reservation string) error {
	return q.host.ReleaseChunkUploadSession(id, reservation)
}

type resourcePolicy struct{ host *service.Service }

func (p resourcePolicy) ResourcePolicy() (resource.Policy, error) {
	row, err := p.host.Platform().RuntimePolicy()
	if err != nil {
		return resource.Policy{}, err
	}
	return resource.Policy{ResourceUploadMB: row.Resource.ResourceUploadMB, GeneratedFileMB: row.Resource.GeneratedFileMB, RecycleBinRetentionDays: row.Resource.RecycleBinRetentionDays}, nil
}

func newResourceRuntime(repo *repository.Repository, svc *service.Service, dataDir string) (*resource.Service, error) {
	if svc == nil || repo == nil || svc.Platform() == nil || svc.StorageApplication == nil || svc.AnnouncementSupport == nil || svc.Canvas() == nil {
		return nil, resource.ErrUnavailable
	}
	runtime, err := resource.New(resource.Dependencies{
		Store: newResourceStore(repo, svc), Settings: resourceSettings{repo: repo, host: svc}, Quota: resourceQuota{host: svc}, Policy: resourcePolicy{host: svc},
		Locker: svc.ResourceStorageLocker(), Worker: svc.WorkerRuntime(), DataDir: dataDir, WorkerID: svc.ResourceWorkerID(),
		SigningKey: svc.ResourceSigningKey, RuntimeSetting: svc.StorageSettingWithRuntimePolicy, OpenPlayback: svc.OpenResourcePlaybackRange,
		StartPlayback: svc.MaybeStartPlaybackTranscode, Activity: svc.RecordResourceActivity, AppearanceReferences: svc.ResourceAppearanceReferences,
		CleanupAnnouncementDrafts: svc.AnnouncementSupport.CleanupStaleAnnouncementImageDrafts, DeleteArchivedAsset: svc.Canvas().DeleteUserAsset,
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
		return runtime.WithStore(newResourceStore(tx, svc))
	}
	return runtime, nil
}
