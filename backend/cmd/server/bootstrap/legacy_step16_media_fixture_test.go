package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"testing"
	"time"
	"yingce/backend/internal/assets"
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

type step16MediaFixtureError struct{ cause, target error }

func (e step16MediaFixtureError) Error() string        { return e.cause.Error() }
func (e step16MediaFixtureError) Unwrap() error        { return e.cause }
func (e step16MediaFixtureError) Is(target error) bool { return target == e.target }
func step16MediaFixtureErrorOf(err error) error {
	for _, pair := range [][2]error{{gorm.ErrRecordNotFound, taskapp.ErrMediaNotFound}, {repository.ErrTaskStateConflict, taskapp.ErrMediaStateConflict}, {repository.ErrTaskProviderRecoveryConflict, taskapp.ErrProviderRecoveryConflict}, {repository.ErrTaskMediaCleaned, taskapp.ErrMediaCleaned}, {repository.ErrResourceCleanupStillReferenced, taskapp.ErrMediaStillReferenced}, {repository.ErrResourceCleanupSetChanged, taskapp.ErrMediaCleanupChanged}, {taskruntime.ErrBillingReview, taskapp.ErrMediaBillingReview}} {
		if errors.Is(err, pair[0]) {
			return step16MediaFixtureError{err, pair[1]}
		}
	}
	return err
}

type step16MediaFixtureStore struct{ *repository.Repository }

func (s step16MediaFixtureStore) Task(id string) (*model.Task, error) {
	v, e := s.Repository.Task(id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) TaskForUser(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForUser(user, id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) TaskForDirectOutput(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForDirectOutput(user, id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) ProjectForUser(user, id string) (*model.Project, error) {
	v, e := s.Repository.ProjectForUser(user, id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) APICallLog(id string) (*model.ApiCallLog, error) {
	v, e := s.Repository.APICallLog(id)
	return v, step16MediaFixtureErrorOf(e)
}
func (s step16MediaFixtureStore) SaveTaskMediaCheckpoint(t *model.Task, raw, stage string) error {
	return step16MediaFixtureErrorOf(s.Repository.SaveTaskMediaCheckpoint(t, raw, stage))
}
func (s step16MediaFixtureStore) RequeueTaskMediaRecovery(t *model.Task, raw string) error {
	return step16MediaFixtureErrorOf(s.Repository.RequeueTaskMediaRecovery(t, raw))
}
func (s step16MediaFixtureStore) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	return step16MediaFixtureErrorOf(s.Repository.DeferRunningTaskForProviderPoll(id, owner, stage, delay))
}
func (s step16MediaFixtureStore) ClaimFailedTaskProviderRecovery(id, user, owner string, ttl time.Duration) error {
	return step16MediaFixtureErrorOf(s.Repository.ClaimFailedTaskProviderRecovery(id, user, owner, ttl))
}
func (s step16MediaFixtureStore) DeleteTaskMediaMirror(user, task, output string, keep bool, r *model.Resource, jobs []model.ResourceDeletionJob) error {
	return step16MediaFixtureErrorOf(s.Repository.DeleteTaskMediaMirror(user, task, output, keep, r, jobs))
}
func (s step16MediaFixtureStore) ChannelProxy(id string) (string, error) {
	v, e := s.Repository.SystemChannel(id)
	if e != nil {
		return "", e
	}
	return v.ProxyURL, nil
}

type step16MediaFixtureBilling struct {
	*taskruntime.BillingCoordinator
}

func (b step16MediaFixtureBilling) CheckRetryEligibility(id string) error {
	return step16MediaFixtureErrorOf(b.BillingCoordinator.CheckRetryEligibility(id))
}

type step16MediaFixtureLifecycle struct{ svc *Host }

func (h step16MediaFixtureLifecycle) SaveMediaCompletion(t *model.Task, raw json.RawMessage) error {
	return h.svc.TaskApplication.SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)
}
func (h step16MediaFixtureLifecycle) ResultPersistenceFailure(t *model.Task, cause error) error {
	_, e := h.svc.TaskApplication.HandleResultPersistenceFailure(t, cause)
	return e
}
func (h step16MediaFixtureLifecycle) MediaSuccess(t *model.Task, settle func() error) error {
	return h.svc.TaskApplication.HandleSuccessWithSettlement(t, settle)
}

type step16MediaFixtureAssetHost struct {
	repo *repository.Repository
	svc  *Host
}

func (h step16MediaFixtureAssetHost) DecodeCheckpoint(t *model.Task) (*taskmod.MediaCheckpoint, error) {
	raw, e := h.svc.TaskMediaRuntime.DecodeCheckpoint(t)
	if e != nil {
		return nil, e
	}
	var c taskmod.MediaCheckpoint
	e = legacyFixtureDecodeStep16TaskWire(raw, &c)
	return &c, e
}
func (h step16MediaFixtureAssetHost) ResourcePolicy() (platform.RuntimeResourcePolicy, error) {
	p, e := h.svc.Platform().RuntimePolicy()
	return p.Resource, e
}
func (h step16MediaFixtureAssetHost) LinkAssetToProject(asset *model.Asset, id string, now time.Time) error {
	p, e := h.repo.NextProjectAssetPosition(id, "")
	if e != nil {
		return e
	}
	_, e = h.repo.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: id, AssetID: asset.ID, Position: p, CreatedAt: now})
	return e
}
func step16RegisterFixtureMedia(repo *repository.Repository, s *Host, t model.Task) error {
	return taskmod.RegisterRecoveredMediaAssets(repo, step16MediaFixtureAssetHost{repo, s}, t)
}

// Construct the real owners. The core fixture Store override below provides the
// exact registration transaction instead of the timeline fixture's rejection.
func injectStep16MediaFixture(t *testing.T, s *Host) *Host {
	t.Helper()
	if s.TaskMediaRuntime != nil {
		return s
	}
	// Legacy Service literals do not execute production composition. Downloads
	// still require the real side-effecting ingest owner, never a nil fallback.
	if s.MediaIngestor == nil {
		s.ConfigureMediaIngestor(assets.NewMediaIngestor("", 0))
	}
	if s.ResourceService == nil {
		injectResourceTestRuntime(t, s)
	}
	injectStep16TimelineTaskOwner(t, s)
	fallback, err := resourceapi.NewGeneratedFallback(s.repo, s.dataDir, func(ctx context.Context, row *model.Resource, body io.Reader) (string, error) {
		setting, e := s.ResourceService.OSSSettingForResource(row.UserID, row)
		if e != nil {
			return "", e
		}
		return storage.PutOSSObjectContext(ctx, s.StorageApplication.StorageSettingWithRuntimePolicy(setting), row.ObjectKey, row.MimeType, row.Size, body)
	}, s.ProjectLog)
	if err != nil {
		t.Fatal(err)
	}
	effects := taskapp.MediaEffects{
		Policy: func() (taskapp.MediaPolicy, error) {
			p, e := s.Platform().RuntimePolicy()
			return taskapp.MediaPolicy{GeneratedFileMB: p.Resource.GeneratedFileMB}, e
		},
		Encrypt: s.EncryptSettingSecret, Decrypt: s.DecryptSettingSecret, DecryptInput: s.DecryptTaskInputJSON, SigningKey: s.SettingsEncryptionKey,
		RequireAdmin: s.RequireAdmin, IsDraining: s.Process.IsDraining, Log: s.ProjectLog, LogAPICall: s.LogAPICall, RunTask: s.Process.Worker().GoTask,
		MediaProject: func(v *model.Task) (string, error) { return taskmod.MediaTaskProject(s.repo, v) }, RegisterRecovered: func(v model.Task) error { return step16RegisterFixtureMedia(s.repo, s, v) }, AudioDuration: func(v model.Task) (int64, error) { return taskmod.AudioOutputDuration(s.repo, v) },
		FinalizeTurnaround: func(v model.Task, raw json.RawMessage) error {
			_, e := s.ProjectRuntime.FinalizeCharacterTurnaroundTask(v, raw)
			return e
		}, RegisterOutput: s.ProjectRuntime.RegisterTaskOutputFromTask, SettleVideo: s.VideoProcessingRuntime.SettleVideoProcessingBilling,
		ResourceActivity: func(user string) { s.AnalyticsApplication.RecordActivity(user, "resource", 1) }, StartPlayback: s.PlaybackRuntime.MaybeStartPlaybackTranscode,
		ResolveConfig: func(raw json.RawMessage) (json.RawMessage, error) {
			var c generation.Config
			if e := legacyFixtureDecodeStep16TaskWire(raw, &c); e != nil {
				return nil, e
			}
			c, e := s.resolveProviderConfig(c)
			if e != nil {
				return nil, e
			}
			return json.Marshal(c)
		},
		HydrateProviderRequestID: func(v *model.Task) { taskmod.HydrateProviderRequestID(s.repo, v) }, PrepareVideoQuery: step16FixtureVideoQuery(s),
	}
	s.TaskMediaRuntime, err = taskapp.NewMediaRuntime(taskapp.MediaDependencies{Store: step16MediaFixtureStore{s.repo}, Resources: s.ResourceService, Quota: s.StorageApplication, Billing: step16MediaFixtureBilling{s.TaskBillingRuntime()}, Lifecycle: step16MediaFixtureLifecycle{s}, Effects: effects, Fallback: fallback, Ingestor: s.MediaIngestor, DataDir: s.dataDir})
	if err != nil {
		t.Fatal(err)
	}
	s.GeneratedMediaFallback = fallback
	attachStep16MediaCompletionFixture(t, s)
	return s
}

func step16FixtureVideoQuery(s *Host) func(context.Context, json.RawMessage) (taskapp.MediaVideoQuery, error) {
	return func(ctx context.Context, raw json.RawMessage) (taskapp.MediaVideoQuery, error) {
		var input generation.Input
		if e := legacyFixtureDecodeStep16TaskWire(raw, &input); e != nil {
			return nil, e
		}
		config, e := s.resolveProviderConfig(input.Config)
		if e != nil {
			return nil, e
		}
		input.Config = config
		ctx = generation.WithProtocolRegistry(ctx, s.step16TestConfigResolver().Registry())
		ctx = generation.EnsureOfficialProtocolAdapter(ctx, config.InterfaceType)
		adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, config.InterfaceType)
		if !ok {
			return nil, kernel.BadAuthRequest("该任务的请求协议不支持安全查询上游状态")
		}
		return func(ctx context.Context, v *model.Task, id string) (json.RawMessage, string, error) {
			ctx = withProviderAnalytics(ctx, s, *v)
			ctx = generation.WithProtocolRegistry(ctx, s.step16TestConfigResolver().Registry())
			result, status, e := generationEngineForContext(ctx).QueryProtocolVideoTask(ctx, input, adapter, id)
			if e != nil || result == nil {
				return nil, status, e
			}
			raw, e := json.Marshal(result)
			return raw, status, e
		}, nil
	}
}
