// Package modelmigration composes the production model owner for offline
// administration. It owns no model validation, routing or billing policy.
package modelmigration

import (
	"encoding/json"
	"path/filepath"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
)

type Service struct {
	owner       *logicalmodel.ManagementRuntime
	coordinator *platform.Coordinator
}

func New(repo *repository.Repository, dataDir string) (*Service, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	plugins, err := plugincenter.New(dataDir)
	if err != nil {
		return nil, err
	}
	coordinator, err := platform.NewCoordinator(repo.Dialect())
	if err != nil {
		if coordinator != nil && coordinator.Redis() != nil {
			_ = coordinator.Redis().Close()
		}
		return nil, err
	}
	service := &Service{coordinator: coordinator}
	service.owner, err = logicalmodel.NewManagementRuntime(logicalmodel.ManagementDependencies{
		Store: modelStore{repo}, Coordinator: modelCoordinator{coordinator},
		VersionCache: platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond),
		NormalizeCapability: func(capability, protocolID, modelName string, raw json.RawMessage) (json.RawMessage, error) {
			var config *generation.ModelCapabilityConfig
			if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
				return nil, err
			}
			normalized, err := provider.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, config, plugins.RegistrySnapshot(), normalizeVideoScreenSpec)
			if err != nil {
				return nil, err
			}
			return json.Marshal(normalized)
		},
		RequireAdmin: channeladmin.RequireAdmin,
		NewAudit:     newAudit,
		AppendAudit: func(actor *model.User, action, kind, id, summary string, raw json.RawMessage) error {
			event, err := newAudit(actor, action, kind, id, summary, raw)
			if err != nil {
				return err
			}
			return repo.AppendAdminAudit(event)
		},
	})
	if err != nil {
		_ = service.Close()
		return nil, err
	}
	return service, nil
}

func newAudit(actor *model.User, action, kind, id, summary string, raw json.RawMessage) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, raw)
}

func normalizeVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	dir, err := plugincenter.OfficialPluginPackageDir()
	if err != nil {
		return nil, err
	}
	pkg, err := plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, err
	}
	return generation.NormalizeAutoDLVideoScreenSpec(profile, modelName, pkg.Info.Manifest.Contributes.Workflows)
}

func (s *Service) Close() error {
	if s != nil && s.coordinator != nil && s.coordinator.Redis() != nil {
		return s.coordinator.Redis().Close()
	}
	return nil
}

func (s *Service) SaveAdminLogicalModel(actor *model.User, id string, request logicalmodel.LogicalModelRequest) (*logicalmodel.AdminLogicalModel, error) {
	if s == nil || s.owner == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	raw, err = s.owner.SaveAdminLogicalModelStateRaw(actor, id, raw, request.SourceChannelModelID)
	if err != nil {
		return nil, err
	}
	var result logicalmodel.AdminLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Service) DeleteAdminLogicalModel(actor *model.User, id string) error {
	if s == nil || s.owner == nil {
		return logicalmodel.ErrRuntimeUnavailable
	}
	return s.owner.DeleteAdminLogicalModel(actor, id)
}

func (s *Service) ResolveLogicalModel(id string, intent logicalmodel.Intent) (*logicalmodel.RoutedModel, error) {
	if s == nil || s.owner == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = s.owner.ResolveLogicalModelStateRaw(id, raw)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRoutedState(raw)
}
