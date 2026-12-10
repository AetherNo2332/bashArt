package resource

import (
	"context"
	"errors"
	"io"
	"reflect"
	"sync"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

var ErrNotFound = errors.New("resource record not found")
var ErrHistoryReferenced = errors.New("resource history referenced")
var ErrUnavailable = kernel.NewAppError(503, "资源服务未配置")

type Policy struct {
	ResourceUploadMB, GeneratedFileMB int64
	RecycleBinRetentionDays           int
}
type PolicyReader interface{ ResourcePolicy() (Policy, error) }
type SettingsPort interface {
	System() (storage.Settings, error)
	User(string) (string, storage.Settings, error)
	UserVersion(string, string) (storage.Settings, error)
	Location(string) (storage.Settings, error)
	UserHistory(string) ([]model.UserOSSSetting, error)
	UserValue(*model.UserOSSSetting) (storage.Settings, error)
}
type QuotaPort interface {
	ReserveUpload(string, int64) (string, error)
	ReserveGenerated(string, int64) (string, error)
	ReserveRetry(string, int64) (string, error)
	ReleaseUpload(string, string, int64)
	ReleaseRetry(string, string, int64)
	CommitUpload(string, int64)
	ReleaseChunkUploadSession(string, string) error
}
type Worker interface {
	GoLoop(func(context.Context)) bool
	GoTask(func()) bool
}
type ReadStore interface {
	Resources(string, int) ([]model.Resource, error)
	Resource(string) (*model.Resource, error)
	ResourceForUser(string, string) (*model.Resource, error)
	ResourceByUploadKey(string, string) (*model.Resource, error)
}
type WriteStore interface {
	CreateResource(*model.Resource) error
	SaveResource(*model.Resource) error
	DeleteResource(string, string) error
	ClaimFailedResourceUpload(string, string) (bool, error)
	SaveReady(*model.Resource, string) error
}
type ReferenceStore interface {
	AssetsForUserIDs(string, []string) ([]model.Asset, error)
	AssetsResourceRecords([]string) ([]model.AssetVersion, []model.AssetRepresentation, error)
	ResourcesForUserIDs(string, []string) ([]model.Resource, error)
	AssetBusinessReferences(string, string) ([]assets.DirectReference, error)
	ReferenceSnapshot(string, []string, []string, bool) (assets.ReferenceSnapshot, error)
	ResourceReferenceSnapshot(string, string, []string) (assets.ReferenceSnapshot, error)
	ResourceStorageReferenceCount(*model.Resource, []string) (int64, error)
	CanvasHistoryReferencesObject(*model.Resource) (bool, error)
}
type DeletionStore interface {
	DeleteAssetsAndResources(string, []string, []string, []model.ResourceDeletionJob, bool) error
	DeleteDetachedResources([]model.Resource, []model.ResourceDeletionJob) error
	ResourceCleanupCandidates(time.Time, time.Time, int) ([]model.Resource, error)
	FindExpiredArchivedAssets(time.Time, int) ([]model.Asset, error)
	ClaimNextResourceDeletionJob(string, time.Duration) (*model.ResourceDeletionJob, error)
	RetryResourceDeletionJob(string, string, string, time.Time) error
	CompleteResourceDeletionJob(string, string) error
}

// FinishOffload describes only optional terminal updates. Nil leaves a column unchanged;
// a pointer to an empty string explicitly clears the prior value.
type FinishOffload struct {
	ErrorCode        *string
	Error            *string
	LocalPlaybackKey *string
	LocalDeleteAfter *time.Time
}
type OffloadStore interface {
	ClaimNextResourceOffloadJob(string, time.Duration) (*model.ResourceOffloadJob, error)
	RetryResourceOffloadJob(string, string, string, string, time.Time) error
	FinishResourceOffloadJob(string, string, model.ResourceOffloadStatus, FinishOffload) error
	SwitchResourceToObjectStorage(*model.ResourceOffloadJob, string) (bool, error)
	MarkLocalResourceMissing(string, string, string, string) error
	DueResourceOffloadCleanups(time.Time, int) ([]model.ResourceOffloadJob, error)
	MarkResourceOffloadLocalDeleted(string) error
	ExpediteResourceOffloadJobs(string, string, string, time.Time) error
	LocalObjectReferenced(string) (bool, error)
}
type DimensionStore interface {
	UpdateUnknownResourceDimensions(string, string, int, int) (bool, error)
	UnknownDimensionLocalVideoResources(string, int) ([]model.Resource, error)
	UserMediaAssetsMentioning(string, string, int) ([]model.Asset, error)
	ReplaceAssetPayloadIfUnchanged(*model.Asset, string, time.Time) (bool, error)
}
type Store interface {
	ReadStore
	WriteStore
	ReferenceStore
	DeletionStore
	OffloadStore
	DimensionStore
}
type Dependencies struct {
	Store                     Store
	Settings                  SettingsPort
	Quota                     QuotaPort
	Policy                    PolicyReader
	Locker                    sync.Locker
	Worker                    Worker
	DataDir, WorkerID         string
	SigningKey                func() ([]byte, error)
	RuntimeSetting            func(storage.Settings) storage.Settings
	OpenPlayback              func(string, string) (*assets.ResourceStream, error)
	StartPlayback             func(*model.Resource)
	Activity                  func(string, string, int)
	AppearanceReferences      func([]string) []string
	CleanupAnnouncementDrafts func()
	DeleteArchivedAsset       func(string, string) error
	RecordStorageResult       func(string, error)
	LogAPICall                func(model.ApiCallLog) error
	// Object writes are injected at the storage boundary; production uses storage.PutOSSObjectContext.
	PutObjectContext func(context.Context, storage.Settings, string, string, int64, io.Reader) (string, error)
	// Origin reads retain historical settings and normalized range semantics.
	GetOriginObjectRange func(storage.Settings, string, string) (*storage.ObjectStream, error)
}
type Service struct {
	repo              Store
	deps              Dependencies
	dataDir, workerID string
	storageMu         sync.Locker
}

func nilPort(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	}
	return false
}
func New(deps Dependencies) (*Service, error) {
	s := &Service{repo: deps.Store, deps: deps, dataDir: deps.DataDir, workerID: deps.WorkerID, storageMu: deps.Locker}
	if err := s.available(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Service) available() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, dep := range []any{s.repo, s.deps.Settings, s.deps.Quota, s.deps.Policy, s.storageMu, s.deps.Worker, s.deps.SigningKey, s.deps.RuntimeSetting, s.deps.OpenPlayback, s.deps.StartPlayback, s.deps.Activity, s.deps.AppearanceReferences, s.deps.CleanupAnnouncementDrafts, s.deps.DeleteArchivedAsset, s.deps.RecordStorageResult, s.deps.LogAPICall, s.deps.PutObjectContext, s.deps.GetOriginObjectRange} {
		if nilPort(dep) {
			return ErrUnavailable
		}
	}
	if s.dataDir == "" {
		return ErrUnavailable
	}
	return nil
}
func (s *Service) WithStore(store Store) (*Service, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	if nilPort(store) {
		return nil, ErrUnavailable
	}
	clone := *s
	clone.repo = store
	clone.deps.Store = store
	return &clone, nil
}

// StartWorkers registers both loops with the injected lifecycle authority.
// Worker.GoLoop supplies the host's cancellation context to each loop.
func (s *Service) StartWorkers() {
	if err := s.available(); err != nil {
		return
	}
	s.StartResourceDeletionWorker(context.Background())
	s.StartResourceOffloadWorker()
}

type WriteRequest struct {
	UserID, Kind, FileName, MimeType string
	Size                             int64
	Width, Height                    int
	DurationMs                       int64
	UploadKey                        *string
	ForceLocal                       bool
	ReservationID                    string
}

func (s *Service) StoreResource(req WriteRequest, body io.Reader) (*model.Resource, bool, error) {
	if err := s.available(); err != nil {
		return nil, false, err
	}
	return s.storeResource(req.UserID, req.Kind, req.FileName, req.MimeType, req.Size, req.Width, req.Height, req.DurationMs, body, req.UploadKey, req.ForceLocal, req.ReservationID)
}
func (s *Service) StoreResourceWithWriter(req WriteRequest, body io.Reader, writer func(*model.Resource, string, io.Reader) (string, error)) (*model.Resource, bool, error) {
	if err := s.available(); err != nil {
		return nil, false, err
	}
	if writer == nil {
		return nil, false, ErrUnavailable
	}
	return s.storeResourceWithWriter(req.UserID, req.Kind, req.FileName, req.MimeType, req.Size, req.Width, req.Height, req.DurationMs, body, req.UploadKey, req.ForceLocal, writer, req.ReservationID)
}
