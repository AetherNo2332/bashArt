package bootstrap

import (
	"log"
	"sync"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
)

// canvasQuotaPolicy resolves the platform quota policy when a check runs. The
// composition root supplies it from the platform owner; keeping it a function
// avoids a second business-domain import in this repository adapter.
type canvasQuotaPolicy func() (canvasQuotaValidators, error)

type canvasQuotaValidators struct {
	Structured  func(repository.UserStorageUsage, string, bool, int64) error
	Replacement func(repository.UserStorageUsage, string, int, int64) error
}

// canvasHost is the canvas domain's composition adapter. It holds the concrete
// owners instead of the bootstrap Host so the domain cannot reach process state.
type canvasHost struct {
	secrets       *secret.Service
	resources     *resource.Service
	storageLocker sync.Locker
	quotaPolicy   canvasQuotaPolicy
	analytics     *analytics.Application
	commands      *commands.Service
	repo          *repository.Repository
	outputs       *resourceOutputAdapter
}

var _ canvas.Host = canvasHost{}

func (h canvasHost) EncryptSecret(value string) (string, error) {
	if h.secrets == nil {
		return "", secret.ErrUnavailable
	}
	return h.secrets.EncryptSettingSecret(value)
}

func (h canvasHost) DecryptSecret(value string) (string, error) {
	if h.secrets == nil {
		return "", secret.ErrUnavailable
	}
	return h.secrets.DecryptSettingSecret(value)
}

func (h canvasHost) OpenResourceRange(userID string, resource *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	if h.resources == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return h.resources.OpenStoredResourceRange(userID, resource, rangeHeader)
}

func (h canvasHost) PrepareResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if h.resources == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return h.resources.PrepareStoredResourceDelivery(userID, resource, options, rangeHeader)
}

func (h canvasHost) WithStorageLock(fn func() error) error {
	if h.storageLocker == nil || fn == nil {
		return canvasapp.ErrUnavailable
	}
	locker := h.storageLocker
	locker.Lock()
	defer locker.Unlock()
	return fn()
}

func (h canvasHost) CanvasQuotaCheck(userID string) (func(*repository.Repository, bool, int64) error, error) {
	if h.quotaPolicy == nil {
		return nil, canvasapp.ErrUnavailable
	}
	validators, err := h.quotaPolicy()
	if err != nil {
		return nil, err
	}
	if validators.Structured == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return func(repo *repository.Repository, creating bool, deltaBytes int64) error {
		if repo == nil {
			return canvasapp.ErrUnavailable
		}
		usage, err := repo.UserStructuredStorageUsage(userID)
		if err != nil {
			return err
		}
		return validators.Structured(usage, "canvas", creating, deltaBytes)
	}, nil
}

func (h canvasHost) StructuredQuota(userID, kind string, creating bool, deltaBytes int64) error {
	if h.repo == nil || h.quotaPolicy == nil {
		return canvasapp.ErrUnavailable
	}
	validators, err := h.quotaPolicy()
	if err != nil {
		return err
	}
	if validators.Structured == nil {
		return canvasapp.ErrUnavailable
	}
	usage, err := h.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return validators.Structured(usage, kind, creating, deltaBytes)
}

func (h canvasHost) StructuredReplacementQuota(userID, kind string, count int, bytes int64) error {
	if h.repo == nil || h.quotaPolicy == nil {
		return canvasapp.ErrUnavailable
	}
	validators, err := h.quotaPolicy()
	if err != nil {
		return err
	}
	if validators.Replacement == nil {
		return canvasapp.ErrUnavailable
	}
	usage, err := h.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return validators.Replacement(usage, kind, count, bytes)
}

func (h canvasHost) DeleteUserAssetWithResources(userID, assetID string, purge bool) error {
	if h.resources == nil {
		return canvasapp.ErrUnavailable
	}
	return h.resources.DeleteUserAssetWithResources(userID, assetID, purge)
}

func (h canvasHost) PurgeUserAssetsWithResources(userID string, assetIDs []string) error {
	if h.resources == nil {
		return canvasapp.ErrUnavailable
	}
	return h.resources.DeleteUserAssetsWithResources(userID, assetIDs, true)
}

func (h canvasHost) RecordActivity(userID, event string, count int) {
	if h.analytics == nil {
		log.Printf("canvas activity owner unavailable: %v", canvasapp.ErrUnavailable)
		return
	}
	h.analytics.RecordActivity(userID, event, count)
}

func (h canvasHost) CanvasCommands() *commands.Service { return h.commands }
