package app

import (
	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type canvasHost struct {
	svc *Service
}

func (h canvasHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.encryptSettingSecret(value)
}

func (h canvasHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.decryptSettingSecret(value)
}

func (h canvasHost) OpenResourceRange(userID string, resource *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.OpenStoredResourceRange(userID, resource, rangeHeader)
}

func (h canvasHost) PrepareResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.PrepareStoredResourceDelivery(userID, resource, options, rangeHeader)
}

func (h canvasHost) WithStorageLock(fn func() error) error {
	if h.svc == nil {
		if fn == nil {
			return nil
		}
		return fn()
	}
	h.svc.storageMu.Lock()
	defer h.svc.storageMu.Unlock()
	return fn()
}

func (h canvasHost) CanvasQuotaCheck(userID string) (func(*repository.Repository, bool, int64) error, error) {
	if h.svc == nil {
		return func(*repository.Repository, bool, int64) error { return nil }, nil
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return nil, err
	}
	return func(repo *repository.Repository, creating bool, deltaBytes int64) error {
		usage, err := repo.UserStructuredStorageUsage(userID)
		if err != nil {
			return err
		}
		return taskmod.ValidateStructuredQuota(usage, "canvas", creating, deltaBytes, policy.Resource)
	}, nil
}

func (h canvasHost) StructuredQuota(userID, kind string, creating bool, deltaBytes int64) error {
	if h.svc == nil {
		return nil
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.svc.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(usage, kind, creating, deltaBytes, policy.Resource)
}

func (h canvasHost) StructuredReplacementQuota(userID, kind string, count int, bytes int64) error {
	if h.svc == nil {
		return nil
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.svc.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredReplacementQuota(usage, kind, count, bytes, policy.Resource)
}

func (h canvasHost) DeleteUserAssetWithResources(userID, assetID string, purge bool) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.DeleteUserAssetWithResources(userID, assetID, purge)
}

func (h canvasHost) PurgeUserAssetsWithResources(userID string, assetIDs []string) error {
	return h.svc.DeleteUserAssetsWithResources(userID, assetIDs, true)
}

func (h canvasHost) RecordActivity(userID, event string, count int) {
	if h.svc == nil {
		return
	}
	h.svc.AnalyticsApplication.RecordActivity(userID, event, count)
}

func (h canvasHost) CanvasCommands() *commands.Service {
	if h.svc == nil {
		return nil
	}
	cmds, _ := h.svc.CanvasCommandServices()
	return cmds
}

// CanvasHost supplies storage policy and resource delivery to the canvas domain.
func (s *Service) CanvasHost() canvas.Host { return canvasHost{svc: s} }

// Canvas returns the domain used by non-HTTP application consumers.
func (s *Service) Canvas() *canvas.Service {
	if s == nil {
		return canvas.New(nil, nil)
	}
	if s.canvas != nil {
		return s.canvas
	}
	return canvas.New(s.repo, s.CanvasHost())
}

// CanvasRealtimeHub shares publication and presence with the HTTP composition root.
func (s *Service) CanvasRealtimeHub() *canvas.RealtimeHub { return s.canvasRealtime }
