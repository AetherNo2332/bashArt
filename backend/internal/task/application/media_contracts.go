package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"time"
	"yingce/backend/internal/assets"
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/audit"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
)

var ErrMediaUnavailable = errors.New("task media dependencies unavailable")
var ErrMediaNotFound = errors.New("task media record not found")
var ErrMediaStateConflict = errors.New("task media state conflict")
var ErrProviderRecoveryConflict = errors.New("task provider recovery conflict")
var ErrMediaCleaned = errors.New("task media cleaned")
var ErrMediaStillReferenced = errors.New("task media still referenced")
var ErrMediaCleanupChanged = errors.New("task media cleanup changed")
var ErrMediaBillingReview = errors.New("task media billing review")

type MediaStore interface {
	Task(string) (*model.Task, error)
	TaskForUser(string, string) (*model.Task, error)
	TasksForControlOwnerIDs(string, string, []string) ([]model.Task, error)
	TaskMediaState(string, string, string) (string, error)
	TaskForDirectOutput(string, string) (*model.Task, error)
	CanvasProjectForUser(string, string) (*model.CanvasProject, error)
	ProjectForUser(string, string) (*model.Project, error)
	SaveSystemSetting(*model.SystemSetting) error
	SystemSettingOptional(string) (*model.SystemSetting, error)
	MediaSyncTasks(string, string, string, string, int) ([]model.Task, error)
	ResourceStorageReferenceCount(*model.Resource, []string) (int64, error)
	DeleteTaskMediaMirror(string, string, string, bool, *model.Resource, []model.ResourceDeletionJob) error
	SaveResource(*model.Resource) error
	SaveTaskMediaCheckpoint(*model.Task, string, string) error
	RequeueTaskMediaRecovery(*model.Task, string) error
	TasksWithPendingMediaCheckpoint(time.Time, string, int) ([]model.Task, error)
	DeferRunningTaskForProviderPoll(string, string, string, time.Duration) error
	APICallLog(string) (*model.ApiCallLog, error)
	BillingOrder(string) (*model.BillingOrder, error)
	ClaimFailedTaskProviderRecovery(string, string, string, time.Duration) error
	ReleaseTaskProviderRecovery(string, string) error
	ChannelProxy(string) (string, error)
	audit.Writer
}
type MediaResourcePort interface {
	ResourceForUploadKey(string, *string) (*model.Resource, error)
	ActiveResourceOSSSetting(string) (storage.Settings, string, bool, error)
	StoreResourceWithWriter(resourceapi.WriteRequest, io.Reader, func(*model.Resource, string, io.Reader) (string, error)) (*model.Resource, bool, error)
	UploadResourceFileWithReservation(string, string, string, int64, string, int, int, int64, io.ReadSeeker, *string) (*model.Resource, error)
	PersistGeneratedMediaResultRaw(string, json.RawMessage, bool) (json.RawMessage, error)
	DrainResourceDeletionJobs(int)
}
type MediaQuotaPort interface {
	ReserveGeneratedResourceQuota(string, int64) (string, error)
	ReleaseUserUploadQuota(string, string, int64)
	CommitUserUploadQuota(string, int64)
	SaveResourceWithinStorageLimit(*model.Resource, string) error
}
type MediaBillingPort interface {
	CheckRetryEligibility(string) error
	BillingOrder(string) (*model.BillingOrder, error)
	RestoreRefundedBilling(string, string) error
	SettleBilling(string, string) error
	MarkBillingUncertain(string, string) error
}
type MediaLifecyclePort interface {
	SaveMediaCompletion(*model.Task, json.RawMessage) error
	ResultPersistenceFailure(*model.Task, error) error
	MediaSuccess(*model.Task, func() error) error
}
type MediaPolicy struct{ GeneratedFileMB int64 }
type MediaVideoQuery func(context.Context, *model.Task, string) (json.RawMessage, string, error)
type MediaEffects struct {
	Policy                   func() (MediaPolicy, error)
	Encrypt                  func(string) (string, error)
	Decrypt                  func(string) (string, error)
	DecryptInput             func(string) (string, error)
	SigningKey               func() ([]byte, error)
	RequireAdmin             func(*model.User) error
	IsDraining               func() bool
	Log                      func(string, string, string, string, string) error
	LogAPICall               func(model.ApiCallLog) error
	RunTask                  func(func()) bool
	MediaProject             func(*model.Task) (string, error)
	RegisterRecovered        func(model.Task) error
	AudioDuration            func(model.Task) (int64, error)
	FinalizeTurnaround       func(model.Task, json.RawMessage) error
	RegisterOutput           func(model.Task) error
	SettleVideo              func(model.Task, string) (bool, error)
	ResourceActivity         func(string)
	StartPlayback            func(*model.Resource)
	ResolveConfig            func(json.RawMessage) (json.RawMessage, error)
	HydrateProviderRequestID func(*model.Task)
	PrepareVideoQuery        func(context.Context, json.RawMessage) (MediaVideoQuery, error)
}
type MediaDependencies struct {
	Store                                     MediaStore
	Resources                                 MediaResourcePort
	Quota                                     MediaQuotaPort
	Billing                                   MediaBillingPort
	Lifecycle                                 MediaLifecyclePort
	Effects                                   MediaEffects
	Fallback                                  *resourceapi.GeneratedFallback
	Ingestor                                  *assets.MediaIngestor
	DataDir                                   string
	DownloadMaxDuration, DownloadStallTimeout time.Duration
}
type MediaRuntime struct {
	repo                                      MediaStore
	resources                                 MediaResourcePort
	quota                                     MediaQuotaPort
	billing                                   MediaBillingPort
	lifecycle                                 MediaLifecyclePort
	effects                                   MediaEffects
	fallback                                  *resourceapi.GeneratedFallback
	ingestor                                  *assets.MediaIngestor
	dataDir                                   string
	downloadMaxDuration, downloadStallTimeout time.Duration
	slots                                     chan struct{}
}

func missingMediaPort(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Chan, reflect.Slice:
		return r.IsNil()
	}
	return false
}
func NewMediaRuntime(d MediaDependencies) (*MediaRuntime, error) {
	for _, v := range []any{d.Store, d.Resources, d.Quota, d.Billing, d.Lifecycle, d.Fallback, d.Ingestor} {
		if missingMediaPort(v) {
			return nil, ErrMediaUnavailable
		}
	}
	e := d.Effects
	for _, v := range []any{e.Policy, e.Encrypt, e.Decrypt, e.DecryptInput, e.SigningKey, e.RequireAdmin, e.IsDraining, e.Log, e.LogAPICall, e.RunTask, e.MediaProject, e.RegisterRecovered, e.AudioDuration, e.FinalizeTurnaround, e.RegisterOutput, e.SettleVideo, e.ResourceActivity, e.StartPlayback, e.ResolveConfig, e.HydrateProviderRequestID, e.PrepareVideoQuery} {
		if missingMediaPort(v) {
			return nil, ErrMediaUnavailable
		}
	}
	if d.DataDir == "" {
		return nil, ErrMediaUnavailable
	}
	if d.DownloadMaxDuration <= 0 {
		d.DownloadMaxDuration = 15 * time.Minute
	}
	if d.DownloadStallTimeout <= 0 {
		d.DownloadStallTimeout = 90 * time.Second
	}
	return &MediaRuntime{repo: d.Store, resources: d.Resources, quota: d.Quota, billing: d.Billing, lifecycle: d.Lifecycle, effects: e, fallback: d.Fallback, ingestor: d.Ingestor, dataDir: d.DataDir, slots: make(chan struct{}, 2), downloadMaxDuration: d.DownloadMaxDuration, downloadStallTimeout: d.DownloadStallTimeout}, nil
}
func (s *MediaRuntime) DecodeCheckpoint(t *model.Task) (json.RawMessage, error) {
	c, err := s.decodeMediaCheckpoint(t)
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}
func (s *MediaRuntime) RegisterRecoveredMediaAssets(t model.Task) error {
	return s.effects.RegisterRecovered(t)
}
func (s *MediaRuntime) AudioOutputDurationMs(t model.Task) (int64, error) {
	return s.effects.AudioDuration(t)
}
func (s *MediaRuntime) mediaTaskProject(t *model.Task) (string, error) {
	return s.effects.MediaProject(t)
}
func (s *MediaRuntime) log(u, t, l, m, d string) error { return s.effects.Log(u, t, l, m, d) }
func (s *MediaRuntime) taskBilling() MediaBillingPort  { return s.billing }
func (s *MediaRuntime) resolveProviderConfigRaw(raw json.RawMessage) (json.RawMessage, error) {
	return s.effects.ResolveConfig(raw)
}
func mediaTaskForOutput(t model.Task) *model.Task { v := taskmod.PublicTask(t); return &v }
