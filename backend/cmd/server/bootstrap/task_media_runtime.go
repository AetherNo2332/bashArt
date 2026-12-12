package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"reflect"

	"yingce/backend/internal/assets"
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	"yingce/backend/internal/storage"
	taskapp "yingce/backend/internal/task/application"
	mediaadapter "yingce/backend/internal/taskadapters/media"
)

// Provider callbacks preserve the one configured Engine/context and provider registry.
type taskMediaOptions struct {
	DataDir                  string
	Service                  *Host
	Repository               *repository.Repository
	Lifecycle                taskapp.MediaLifecyclePort
	Ingestor                 *assets.MediaIngestor
	ResolveConfig            func(json.RawMessage) (json.RawMessage, error)
	HydrateProviderRequestID func(*model.Task)
	PrepareVideoQuery        func(context.Context, json.RawMessage) (taskapp.MediaVideoQuery, error)
}

func missingMediaDependency(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Chan, reflect.Map, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func newTaskMediaRuntime(o taskMediaOptions) (*taskapp.MediaRuntime, *resourceapi.GeneratedFallback, error) {
	s, repo := o.Service, o.Repository
	for _, value := range []any{s, repo, o.Lifecycle, o.ResolveConfig, o.HydrateProviderRequestID, o.PrepareVideoQuery} {
		if missingMediaDependency(value) {
			return nil, nil, taskapp.ErrMediaUnavailable
		}
	}
	for _, value := range []any{s.ResourceService, s.StorageApplication, s.ProjectRuntime, s.AnalyticsApplication, s.PlaybackRuntime, s.VideoProcessingRuntime, s.SettingsSecrets} {
		if missingMediaDependency(value) {
			return nil, nil, taskapp.ErrMediaUnavailable
		}
	}
	billing, err := mediaadapter.NewBilling(s.TaskBillingRuntime())
	if err != nil {
		return nil, nil, err
	}
	put := func(ctx context.Context, row *model.Resource, body io.Reader) (string, error) {
		setting, err := s.ResourceService.OSSSettingForResource(row.UserID, row)
		if err != nil {
			return "", err
		}
		return storage.PutOSSObjectContext(ctx, s.StorageApplication.StorageSettingWithRuntimePolicy(setting), row.ObjectKey, row.MimeType, row.Size, body)
	}
	fallback, err := resourceapi.NewGeneratedFallback(repo, o.DataDir, put, s.ProjectLog)
	if err != nil {
		return nil, nil, err
	}
	var runtime *taskapp.MediaRuntime
	effects := taskapp.MediaEffects{
		Policy: func() (taskapp.MediaPolicy, error) {
			p, e := s.Platform().RuntimePolicy()
			return taskapp.MediaPolicy{GeneratedFileMB: p.Resource.GeneratedFileMB}, e
		},
		Encrypt: s.EncryptSettingSecret, Decrypt: s.DecryptSettingSecret, DecryptInput: s.DecryptTaskInputJSON, SigningKey: s.SettingsEncryptionKey,
		RequireAdmin: s.RequireAdmin, IsDraining: s.Process.IsDraining, Log: s.ProjectLog, LogAPICall: s.LogAPICall,
		RunTask:           s.Process.Worker().GoTask,
		MediaProject:      func(t *model.Task) (string, error) { return mediaProject(repo, t) },
		RegisterRecovered: func(t model.Task) error { return registerRecoveredMedia(repo, s, runtime, t) },
		AudioDuration:     func(t model.Task) (int64, error) { return audioOutputDuration(repo, t) },
		FinalizeTurnaround: func(t model.Task, raw json.RawMessage) error {
			_, e := s.ProjectRuntime.FinalizeCharacterTurnaroundTask(t, raw)
			return e
		},
		RegisterOutput: s.ProjectRuntime.RegisterTaskOutputFromTask, SettleVideo: s.VideoProcessingRuntime.SettleVideoProcessingBilling,
		ResourceActivity: func(user string) { s.AnalyticsApplication.RecordActivity(user, "resource", 1) }, StartPlayback: s.PlaybackRuntime.MaybeStartPlaybackTranscode,
		ResolveConfig: o.ResolveConfig, HydrateProviderRequestID: o.HydrateProviderRequestID, PrepareVideoQuery: o.PrepareVideoQuery,
	}
	runtime, err = taskapp.NewMediaRuntime(taskapp.MediaDependencies{Store: taskstore.New(repo), Resources: s.ResourceService, Quota: s.StorageApplication, Billing: billing, Lifecycle: o.Lifecycle, Effects: effects, Fallback: fallback, Ingestor: o.Ingestor, DataDir: o.DataDir})
	if err != nil {
		return nil, nil, err
	}
	return runtime, fallback, nil
}
