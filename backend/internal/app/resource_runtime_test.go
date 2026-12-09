package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/transcode"
)

// Old test names alias their authoritative domain types; no production facade.
type ResourceAccessOptions = assets.AccessOptions
type ResourceAccessRequest = assets.AccessRequest
type ResourceAccess = assets.ResourceAccess
type ResourceAccessFailure = resource.ResourceAccessFailure
type ResourceAccessResult = resource.ResourceAccessResult
type ResourceDelivery = assets.ResourceDelivery
type ResourceStream = assets.ResourceStream
type resourceUsage = assets.ResourceUsage
type remoteResourcePayload = resource.RemotePayload
type mediaProbeInfo = transcode.ProbeResult

var normalizedResourceUploadKey = resource.NormalizedUploadKey
var resourceOccupiedMessage = assets.OccupiedMessage
var collectOwnedAssetDocumentReferences = assets.CollectOwnedDocumentReferences
var documentReferencesResources = assets.DocumentReferences
var resourceStorageIdentity = resource.StorageIdentity
var normalizeSingleByteRange = resource.NormalizeSingleByteRange
var downloadRemoteResource = resource.DownloadRemoteResource
var probeMediaFile = transcode.ProbeFile
var parseMediaProbeOutput = transcode.ParseProbeOutput
var mediaProbeTag = transcode.ProbeTag
var resourceDeletionRetryDelay = resource.ResourceDeletionRetryDelay
var resourceOffloadRetryDelay = resource.ResourceOffloadRetryDelay
var imageDimensions = assets.ImageDimensions
var validateStructuredStorageQuotaWithPolicy = taskmod.ValidateStructuredQuota
var getOriginOSSObjectRange = storage.GetOriginObjectRange

// Test-only composition mirrors cmd/server/resource_runtime.go. Repository
// adaptation is shared by root and transaction-scoped writers; domain rules stay in resource.
// resourceTestStore keeps every resource write, reference read and outbox on the
// repository supplied by the caller, including task completion transactions.
type resourceTestStore struct {
	*repository.Repository
	host *Service
}

var _ resource.Store = (*resourceTestStore)(nil)
var _ resource.SettingsPort = resourceTestSettings{}
var _ resource.QuotaPort = resourceTestQuota{}
var _ resource.PolicyReader = resourceTestPolicy{}

func resourceTestMapError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, resource.ErrNotFound},
		{storage.ErrNotFound, resource.ErrNotFound},
		{repository.ErrCanvasHistoryResourceReferenced, resource.ErrHistoryReferenced},
	} {
		if errors.Is(err, pair[0]) {
			return &storageTestStorageMappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

func newResourceTestStore(repo *repository.Repository, host *Service) *resourceTestStore {
	return &resourceTestStore{Repository: repo, host: host}
}
func (s *resourceTestStore) Resource(id string) (*model.Resource, error) {
	v, e := s.Repository.Resource(id)
	return v, resourceTestMapError(e)
}
func (s *resourceTestStore) ResourceForUser(userID, id string) (*model.Resource, error) {
	v, e := s.Repository.ResourceForUser(userID, id)
	return v, resourceTestMapError(e)
}
func (s *resourceTestStore) ResourceByUploadKey(userID, key string) (*model.Resource, error) {
	v, e := s.Repository.ResourceByUploadKey(userID, key)
	return v, resourceTestMapError(e)
}
func (s *resourceTestStore) SaveReady(row *model.Resource, reservation string) error {
	if s == nil || s.Repository == nil || s.host == nil || s.host.StorageApplication == nil {
		return resource.ErrUnavailable
	}
	limits, err := s.host.ResourceSaveLimits(row.UserID)
	if err != nil {
		return err
	}
	return storage.UploadReservationError(storageTestMapStorageError(s.Repository.SaveResourceWithinStorageLimit(row, limits.StoredLimit, limits.DailyLimit, reservation)))
}
func (s *resourceTestStore) DeleteAssetsAndResources(userID string, assetIDs, resourceIDs []string, jobs []model.ResourceDeletionJob, purge bool) error {
	return resourceTestMapError(s.Repository.DeleteAssetsAndResources(userID, assetIDs, resourceIDs, jobs, purge))
}
func (s *resourceTestStore) AssetBusinessReferences(userID, id string) ([]assets.DirectReference, error) {
	rows, err := s.Repository.AssetBusinessReferences(userID, id)
	if err != nil {
		return nil, err
	}
	return resourceTestDirectReferences(rows), nil
}
func resourceTestDirectReferences(rows []repository.ResourceDirectReference) []assets.DirectReference {
	values := make([]assets.DirectReference, 0, len(rows))
	for _, r := range rows {
		values = append(values, assets.DirectReference{ResourceID: r.ResourceID, Kind: r.Kind, ID: r.ID, Title: r.Title})
	}
	return values
}
func resourceTestReferenceProjection(row repository.ResourceReferenceSnapshot) assets.ReferenceSnapshot {
	value := assets.ReferenceSnapshot{Direct: resourceTestDirectReferences(row.Direct), Documents: make([]assets.DocumentReference, 0, len(row.Documents))}
	for _, r := range row.Documents {
		value.Documents = append(value.Documents, assets.DocumentReference{Kind: r.Kind, ID: r.ID, Title: r.Title, TaskStatus: string(r.TaskStatus), PrimaryJSON: r.PrimaryJSON, SecondaryJSON: r.SecondaryJSON})
	}
	return value
}
func (s *resourceTestStore) ReferenceSnapshot(userID string, assetIDs, ownedIDs []string, purge bool) (assets.ReferenceSnapshot, error) {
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
	return resourceTestReferenceProjection(row), nil
}
func (s *resourceTestStore) ResourceReferenceSnapshot(userID, excludingID string, ids []string) (assets.ReferenceSnapshot, error) {
	row, err := s.Repository.ResourceReferenceSnapshot(userID, excludingID, ids)
	if err != nil {
		return assets.ReferenceSnapshot{}, err
	}
	return resourceTestReferenceProjection(row), nil
}
func (s *resourceTestStore) FinishResourceOffloadJob(id, owner string, status model.ResourceOffloadStatus, finish resource.FinishOffload) error {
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

type resourceTestSettings struct {
	repo *repository.Repository
	host *Service
}

func (s resourceTestSettings) System() (storage.Settings, error) {
	return s.host.ReadPlatformStorageSetting()
}
func (s resourceTestSettings) User(userID string) (string, storage.Settings, error) {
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
func (s resourceTestSettings) UserVersion(userID, id string) (storage.Settings, error) {
	row, err := s.repo.UserOSSSettingForUser(userID, id)
	if err != nil {
		return storage.Settings{}, resourceTestMapError(err)
	}
	return s.UserValue(row)
}
func (s resourceTestSettings) UserValue(row *model.UserOSSSetting) (storage.Settings, error) {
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
func (s resourceTestSettings) Location(id string) (storage.Settings, error) {
	_, value, err := s.host.StorageLocationValue(id)
	return value, resourceTestMapError(err)
}
func (s resourceTestSettings) UserHistory(userID string) ([]model.UserOSSSetting, error) {
	return s.repo.UserOSSSettingsForUser(userID)
}

type resourceTestQuota struct{ host *Service }

func (q resourceTestQuota) ReserveUpload(id string, n int64) (string, error) {
	return q.host.ReserveUserUploadQuota(id, n)
}
func (q resourceTestQuota) ReserveGenerated(id string, n int64) (string, error) {
	return q.host.ReserveGeneratedResourceQuota(id, n)
}
func (q resourceTestQuota) ReserveRetry(id string, n int64) (string, error) {
	return q.host.ReserveRetryUploadQuota(id, n)
}
func (q resourceTestQuota) ReleaseUpload(id, day string, n int64) {
	q.host.ReleaseUserUploadQuota(id, day, n)
}
func (q resourceTestQuota) ReleaseRetry(id, day string, n int64) {
	q.host.ReleaseRetryUploadQuota(id, day, n)
}
func (q resourceTestQuota) CommitUpload(id string, n int64) { q.host.CommitUserUploadQuota(id, n) }
func (q resourceTestQuota) ReleaseChunkUploadSession(id, reservation string) error {
	return q.host.ReleaseChunkUploadSession(id, reservation)
}

type resourceTestPolicy struct{ host *Service }

func (p resourceTestPolicy) ResourcePolicy() (resource.Policy, error) {
	row, err := p.host.Platform().RuntimePolicy()
	if err != nil {
		return resource.Policy{}, err
	}
	return resource.Policy{ResourceUploadMB: row.Resource.ResourceUploadMB, GeneratedFileMB: row.Resource.GeneratedFileMB, RecycleBinRetentionDays: row.Resource.RecycleBinRetentionDays}, nil
}

func newResourceTestRuntime(repo *repository.Repository, svc *Service, dataDir string) (*resource.Service, error) {
	if svc == nil || repo == nil || svc.Platform() == nil || svc.StorageApplication == nil || svc.Canvas() == nil {
		return nil, resource.ErrUnavailable
	}
	if svc.GeneratedMediaFallback == nil {
		fallback, err := resource.NewGeneratedFallback(repo, dataDir, func(ctx context.Context, row *model.Resource, body io.Reader) (string, error) {
			if svc.ResourceService == nil {
				return "", resource.ErrUnavailable
			}
			setting, err := svc.ResourceService.OSSSettingForResource(row.UserID, row)
			if err != nil {
				return "", err
			}
			return putOSSObjectContext(ctx, svc.StorageSettingWithRuntimePolicy(setting), row.ObjectKey, row.MimeType, row.Size, body)
		}, svc.ProjectLog)
		if err != nil {
			return nil, err
		}
		svc.GeneratedMediaFallback = fallback
	}
	runtime, err := resource.New(resource.Dependencies{
		Store: newResourceTestStore(repo, svc), Settings: resourceTestSettings{repo: repo, host: svc}, Quota: resourceTestQuota{host: svc}, Policy: resourceTestPolicy{host: svc},
		Locker: svc.ResourceStorageLocker(), Worker: svc.WorkerRuntime(), DataDir: dataDir, WorkerID: svc.ResourceWorkerID(),
		SigningKey: svc.ResourceSigningKey, RuntimeSetting: svc.StorageSettingWithRuntimePolicy, OpenPlayback: svc.OpenResourcePlaybackRange,
		StartPlayback: svc.MaybeStartPlaybackTranscode, Activity: svc.RecordResourceActivity, AppearanceReferences: svc.ResourceAppearanceReferences,
		CleanupAnnouncementDrafts: func() { svc.AnnouncementSupport.CleanupStaleAnnouncementImageDrafts() }, DeleteArchivedAsset: svc.Canvas().DeleteUserAsset,
		RecordStorageResult: func(key string, err error) {
			svc.GeneratedMediaFallback.RecordResourceStorageResult(key, err)
		}, LogAPICall: svc.LogAPICall, PutObjectContext: func(ctx context.Context, setting storage.Settings, key, mime string, size int64, body io.Reader) (string, error) {
			return putOSSObjectContext(ctx, setting, key, mime, size, body)
		},
		GetOriginObjectRange: func(setting storage.Settings, key, header string) (*storage.ObjectStream, error) {
			return getOriginOSSObjectRange(setting, key, header)
		},
	})
	if err != nil {
		return nil, err
	}
	svc.ResourceWriterForStore = func(tx *repository.Repository) (*resource.Service, error) {
		if tx == nil {
			return nil, resource.ErrUnavailable
		}
		return runtime.WithStore(newResourceTestStore(tx, svc))
	}
	return runtime, nil
}

func injectResourceTestRuntime(t *testing.T, svc *Service) *Service {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("resource test requires a repository")
	}
	if svc.dataDir == "" {
		svc.dataDir = t.TempDir()
	}
	injectStep15AppearanceTestRuntime(t, svc)
	injectStep15MediaTestRuntime(t, svc)
	if svc.StorageApplication == nil {
		injectStorageTestRuntime(t, svc)
	}
	if svc.AnnouncementSupport == nil {
		configureProductTestService(svc)
	}
	// Platform(), Canvas() and WorkerRuntime() construct their real host-bound
	// implementations for legacy Service literals; none are dummy ports.
	svc.Platform()
	injectCanvasCreationTestRuntime(t, svc)
	svc.WorkerRuntime()
	if svc.APICallRecording == nil {
		injectAdminRecordingTestRuntime(t, svc)
	}
	runtime, err := newResourceTestRuntime(svc.repo, svc, svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.ResourceService = runtime
	return svc
}

// Legacy test composition keeps announcement callbacks bound to the same runtime.
func (s *Service) AnnouncementResourceDeps() announcement.Deps {
	return announcement.Deps{
		LockImages: func() (func(), error) {
			if s == nil {
				return nil, resource.ErrUnavailable
			}
			lock := s.ResourceStorageLocker()
			lock.Lock()
			return lock.Unlock, nil
		},
		Upload: func(id string, h *multipart.FileHeader, kind string) (*model.Resource, error) {
			return s.UploadResource(id, h, kind, 0, 0, 0)
		},
		DeleteObject: func(id string, r *model.Resource) error { return s.ResourceService.DeleteStoredResourceObject(id, r) },
		DeletionJobs: func(r *model.Resource) []model.ResourceDeletionJob {
			if r == nil {
				return nil
			}
			return resource.DeletionJobs(r.UserID, []model.Resource{*r})
		},
		OpenRange: func(id string, r *model.Resource, header string) (*assets.ResourceStream, error) {
			return s.OpenStoredResourceRange(id, r, header)
		},
		PrepareDelivery: func(id string, r *model.Resource, o assets.AccessOptions, header string) (*assets.ResourceDelivery, error) {
			return s.PrepareStoredResourceDelivery(id, r, o, header)
		},
	}
}
func (s *Service) ensureResourceHasNoBusinessReferences(r *model.Resource, ignored ...repository.ResourceDirectReference) error {
	if s == nil || s.AnnouncementSupport == nil {
		return resource.ErrUnavailable
	}
	return s.AnnouncementSupport.EnsureResourceHasNoBusinessReferences(r, resourceTestDirectReferences(ignored)...)
}

// Private-name shims are test-only calls into the authoritative domain.
func (s *Service) storeResource(userID, kind, fileName, mime string, size int64, width, height int, duration int64, body io.Reader, key *string, local bool, reservations ...string) (*model.Resource, bool, error) {
	req := resource.WriteRequest{UserID: userID, Kind: kind, FileName: fileName, MimeType: mime, Size: size, Width: width, Height: height, DurationMs: duration, UploadKey: key, ForceLocal: local}
	if len(reservations) > 0 {
		req.ReservationID = reservations[0]
	}
	return s.StoreResource(req, body)
}
func (s *Service) storeFetchedResource(id string, existing *model.Resource, key *string, name string, data []byte, width, height int, duration int64) (*model.Resource, error) {
	return s.StoreFetchedResource(id, existing, key, name, data, width, height, duration)
}
func (s *Service) resourceForUploadKey(id string, key *string) (*model.Resource, error) {
	return s.ResourceForUploadKey(id, key)
}
func (s *Service) retryStoredResource(id string, r *model.Resource, kind, mime string, size int64, body io.Reader) (*model.Resource, error) {
	return s.RetryStoredResource(id, r, kind, mime, size, body)
}
func (s *Service) prepareResourceDelivery(id string, r *model.Resource, o ResourceAccessOptions, h string) (*ResourceDelivery, error) {
	return s.PrepareStoredResourceDelivery(id, r, o, h)
}
func (s *Service) deleteUserAssetWithResources(id, asset string, purge bool) error {
	return s.DeleteUserAssetWithResources(id, asset, purge)
}
func (s *Service) deleteLocalResourceObject(key string) error {
	return s.DeleteLocalResourceObject(key)
}
func (s *Service) cleanupDetachedUserResources(id string, r []model.Resource) error {
	return s.CleanupDetachedUserResources(id, r)
}
func (s *Service) cleanupExpiredArchivedAssets()       { s.CleanupExpiredArchivedAssets() }
func (s *Service) drainResourceDeletionJobs(limit int) { s.DrainResourceDeletionJobs(limit) }
func (s *Service) processResourceOffloadJob(ctx context.Context, j *model.ResourceOffloadJob, owner string, blocked map[string]bool) {
	s.ProcessResourceOffloadJob(ctx, j, owner, blocked)
}
func (s *Service) activeResourceOSSSetting(id string) (storage.Settings, string, bool, error) {
	return s.ActiveResourceOSSSetting(id)
}
func (s *Service) ossSettingForResource(id string, r *model.Resource) (storage.Settings, error) {
	return s.OSSSettingForResource(id, r)
}
func (s *Service) probeStoredResourceMedia(ctx context.Context, r *model.Resource) (mediaProbeInfo, error) {
	return s.ProbeStoredResourceMedia(ctx, r)
}
func (s *Service) signPublicResource(id, expires string) (string, error) {
	return s.SignPublicResource(id, expires)
}
func (s *Service) verifyPublicResourceSignature(id, expires, sig string) error {
	return s.VerifyPublicResourceSignature(id, expires, sig)
}
func resourceDeletionJobs(id string, objects map[string]*model.Resource) []model.ResourceDeletionJob {
	rows := make([]model.Resource, 0, len(objects))
	for _, r := range objects {
		if r != nil {
			rows = append(rows, *r)
		}
	}
	return resource.DeletionJobs(id, rows)
}
func (s *Service) persistGeneratedMediaResult(id string, value map[string]interface{}) (map[string]interface{}, error) {
	return s.resourceTestPersistResult(id, value, false)
}
func (s *Service) persistLegacyGeneratedMediaResult(id string, value map[string]interface{}) (map[string]interface{}, error) {
	return s.resourceTestPersistResult(id, value, true)
}
func (s *Service) resourceTestPersistResult(id string, value map[string]interface{}, legacy bool) (map[string]interface{}, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	raw, err = s.PersistGeneratedMediaResultRaw(id, raw, legacy)
	if err != nil {
		return nil, err
	}
	var result map[string]interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func resourceStorageMatches(setting storage.Settings, r *model.Resource) bool {
	if r == nil {
		return false
	}
	return storage.StorageLocationMatches(setting, r.Provider, r.Endpoint, r.Bucket)
}

var ossSettingForProvider = storage.SettingForProvider

func validateActiveOSSSetting(setting storage.Settings, disabled, incomplete string) (storage.Settings, error) {
	return storage.ValidateActiveSetting(setting, supportedOSSProvider, disabled, unsupportedOSSProviderMessage, incomplete)
}
func ossObjectKey(setting storage.Settings, id, kind, name, mime string, now time.Time) string {
	return assets.OSSObjectKey(setting.PathPrefix, id, kind, name, mime, now, newID())
}

var resourceFileURL = assets.FileURL
var resourceIDFromFileURL = assets.IDFromFileURL

func (s *Service) reserveChunkedUploadQuota(id string, size int64) (string, error) {
	return s.ReserveChunkedUploadQuota(id, size)
}

// The URL is produced by the real access authority, including session/purpose signing.
func (s *Service) sessionResourceAccessURL(id string, variant assets.ResourceVariant, expires time.Time, options ResourceAccessOptions) (string, error) {
	options.Variant = variant
	options.ExpiresAt = expires
	access, err := s.ResolveResourceAccess(&model.Resource{ID: id, Provider: "local", Status: model.ResourceStatusReady, MimeType: "image/png"}, options)
	if err != nil {
		return "", err
	}
	return access.URL, nil
}
