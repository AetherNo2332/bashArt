package main

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// arkResourceHost is the resource owner's narrow capability surface. Neither the
// domain nor this contract exposes the app host, repository, database or Redis.
type arkResourceHost interface {
	EncryptSettingSecret(string) (string, error)
	DecryptSettingSecret(string) (string, error)
	ResourceStorageLocker() sync.Locker
	Resource(string, string) (*model.Resource, error)
	ProviderResourceURL(*model.Resource, time.Time) (string, error)
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	PrepareStoredResourceDelivery(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
	StoreFetchedResource(string, *model.Resource, *string, string, []byte, int, int, int64) (*model.Resource, error)
	ResourceForUploadKey(string, *string) (*model.Resource, error)
}

type arkRuntimePolicy interface {
	FeatureEnabled(string) (bool, error)
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

type arkAuditWriter interface {
	AppendAdminAudit(*model.User, string, string, string, string, any) error
}

var (
	_ handler.ArkOverviewPort   = (*ark.Service)(nil)
	_ handler.ArkGroupPort      = (*ark.Service)(nil)
	_ handler.ArkAssetPort      = (*ark.Service)(nil)
	_ handler.ArkSessionPort    = (*ark.Service)(nil)
	_ handler.ArkAdminGroupPort = (*ark.Service)(nil)
	_ handler.ArkReviewPort     = (*ark.Service)(nil)
	_ handler.ArkSettingsPort   = (*ark.Service)(nil)
)

// newArkRuntime creates exactly one instance. The caller shares it with app,
// handlers and the existing worker; no process-global store is configured.
func newArkRuntime(store ark.Store, resources arkResourceHost, policy arkRuntimePolicy, audit arkAuditWriter) (*ark.Service, error) {
	if ark.NilPort(store) || ark.NilPort(resources) || ark.NilPort(policy) || ark.NilPort(audit) {
		return nil, ark.ErrUnavailable
	}
	lock := resources.ResourceStorageLocker()
	if ark.NilPort(lock) {
		return nil, ark.ErrUnavailable
	}
	host := &ark.Host{
		FeatureEnabled:            policy.FeatureEnabled,
		EncryptSecret:             resources.EncryptSettingSecret,
		DecryptSecret:             resources.DecryptSettingSecret,
		RequireAdmin:              channeladmin.RequireAdmin,
		AppendAdminAudit:          audit.AppendAdminAudit,
		NormalizePage:             ark.NormalizePage,
		NewID:                     kernel.NewID,
		NewRandomToken:            auth.RandomToken,
		LockStorage:               lock.Lock,
		UnlockStorage:             lock.Unlock,
		Resource:                  resources.Resource,
		ResourceURL:               resources.ProviderResourceURL,
		OpenResource:              resources.OpenResource,
		ImageDimensions:           assets.ImageDimensions,
		ResourceFileURL:           assets.FileURL,
		NormalizeResourceProvider: normalizeArkResourceProvider,
		PrepareResourceDelivery:   resources.PrepareStoredResourceDelivery,
		ValidateAssetQuota: func(usage ark.UserStorageUsage, deltaBytes int64) error {
			return validateArkAssetQuota(policy, usage, deltaBytes)
		},
		StoreFetchedResource:  resources.StoreFetchedResource,
		ResourceForUploadKey:  resources.ResourceForUploadKey,
		NormalizeUploadKey:    assets.NormalizedUploadKey,
		ValidatePublicBaseURL: payment.ValidatePublicBaseURL,
	}
	return ark.NewChecked(store, host)
}

func validateArkAssetQuota(policy arkRuntimePolicy, usage ark.UserStorageUsage, deltaBytes int64) error {
	current, err := policy.RuntimePolicy()
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(repository.UserStorageUsage{
		AssetCount: usage.AssetCount, AssetBytes: usage.AssetBytes,
		CanvasCount: usage.CanvasCount, CanvasBytes: usage.CanvasBytes,
		TaskCount: usage.TaskCount, TaskBytes: usage.TaskBytes,
		APICallCount: usage.APICallCount,
	}, "asset", true, deltaBytes, current.Resource)
}

// This normalization was private to app. Keep its exact empty->local behavior;
// no exported assets normalization with this contract exists at this snapshot.
func normalizeArkResourceProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return "local"
	}
	return provider
}

// startArkMaintenance attaches the one loop to the already-started domain
// worker. It fails closed if lifecycle admission is unavailable or draining.
func startArkMaintenance(runtime *ark.Service, runLoop func(func(context.Context)) bool) error {
	if err := runtime.Ready(); err != nil {
		return err
	}
	if runLoop == nil || !runLoop(runtime.MaintenanceLoop) {
		return ark.ErrUnavailable
	}
	return nil
}

// Construction validates the dependencies without admitting work. The returned
// starter runs after app.StartWorker has started the shared lifecycle owner.
func newArkMaintenanceStarter(runtime *ark.Service, runLoop func(func(context.Context)) bool) (func(), error) {
	if err := runtime.Ready(); err != nil {
		return nil, err
	}
	if runLoop == nil {
		return nil, ark.ErrUnavailable
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if err := startArkMaintenance(runtime, runLoop); err != nil {
				slog.Error("ark maintenance worker unavailable", "error", err)
			}
		})
	}, nil
}
