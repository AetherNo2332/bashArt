package bootstrap

import (
	"log"
	"yingce/backend/internal/assets"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type canvasHost struct {
	svc      *Host
	repo     *repository.Repository
	commands *commands.Service
}

func (h canvasHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil || h.svc.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.EncryptSettingSecret(value)
}

func (h canvasHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil || h.svc.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.DecryptSettingSecret(value)
}

func (h canvasHost) OpenResourceRange(userID string, resource *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return h.svc.OpenStoredResourceRange(userID, resource, rangeHeader)
}

func (h canvasHost) PrepareResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return h.svc.PrepareStoredResourceDelivery(userID, resource, options, rangeHeader)
}

func (h canvasHost) WithStorageLock(fn func() error) error {
	if h.svc == nil || fn == nil {
		return canvasapp.ErrUnavailable
	}
	h.svc.ResourceStorageLocker().Lock()
	defer h.svc.ResourceStorageLocker().Unlock()
	return fn()
}

func (h canvasHost) CanvasQuotaCheck(userID string) (func(*repository.Repository, bool, int64) error, error) {
	if h.svc == nil || h.svc.Platform() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return nil, err
	}
	return func(repo *repository.Repository, creating bool, deltaBytes int64) error {
		if repo == nil {
			return canvasapp.ErrUnavailable
		}
		usage, err := repo.UserStructuredStorageUsage(userID)
		if err != nil {
			return err
		}
		return taskmod.ValidateStructuredQuota(usage, "canvas", creating, deltaBytes, policy.Resource)
	}, nil
}

func (h canvasHost) StructuredQuota(userID, kind string, creating bool, deltaBytes int64) error {
	if h.svc == nil || h.repo == nil || h.svc.Platform() == nil {
		return canvasapp.ErrUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(usage, kind, creating, deltaBytes, policy.Resource)
}

func (h canvasHost) StructuredReplacementQuota(userID, kind string, count int, bytes int64) error {
	if h.svc == nil || h.repo == nil || h.svc.Platform() == nil {
		return canvasapp.ErrUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredReplacementQuota(usage, kind, count, bytes, policy.Resource)
}

func (h canvasHost) DeleteUserAssetWithResources(userID, assetID string, purge bool) error {
	if h.svc == nil || h.svc.ResourceService == nil {
		return canvasapp.ErrUnavailable
	}
	return h.svc.DeleteUserAssetWithResources(userID, assetID, purge)
}

func (h canvasHost) PurgeUserAssetsWithResources(userID string, assetIDs []string) error {
	if h.svc == nil || h.svc.ResourceService == nil {
		return canvasapp.ErrUnavailable
	}
	return h.svc.DeleteUserAssetsWithResources(userID, assetIDs, true)
}

func (h canvasHost) RecordActivity(userID, event string, count int) {
	if h.svc == nil || h.svc.AnalyticsApplication == nil {
		log.Printf("canvas activity owner unavailable: %v", canvasapp.ErrUnavailable)
		return
	}
	h.svc.AnalyticsApplication.RecordActivity(userID, event, count)
}

func (h canvasHost) CanvasCommands() *commands.Service { return h.commands }
