package logicalmodel

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
)

// ManagementDependencies excludes task submission, billing and media execution.
// ManagementRuntime exposes only administration and the production route resolver;
// its private Runtime cannot be used as a partially configured task runtime.
type ManagementDependencies struct {
	Store               StorePort
	VersionCache        VersionCachePort
	Coordinator         CoordinatorPort
	NormalizeCapability func(string, string, string, json.RawMessage) (json.RawMessage, error)
	RequireAdmin        func(*model.User) error
	AppendAudit         func(*model.User, string, string, string, string, json.RawMessage) error
	NewAudit            func(*model.User, string, string, string, string, json.RawMessage) (*model.AdminAuditEvent, error)
}

type ManagementRuntime struct{ runtime *Runtime }

func NewManagementRuntime(d ManagementDependencies) (*ManagementRuntime, error) {
	for _, dependency := range []any{d.Store, d.VersionCache, d.NormalizeCapability, d.RequireAdmin, d.AppendAudit, d.NewAudit} {
		if missingDependency(dependency) {
			return nil, ErrRuntimeUnavailable
		}
	}
	runtime := &Runtime{
		deps: RuntimeDependencies{NormalizeCapability: d.NormalizeCapability, RequireAdmin: d.RequireAdmin, AppendAudit: d.AppendAudit, NewAudit: d.NewAudit},
		repo: runtimeStore{port: d.Store, ctx: context.Background()}, coordinator: d.Coordinator,
		routeVersionReadCache: d.VersionCache, routeCatalogTTL: 30 * time.Second,
		routeCatalogMaxStale: 5 * time.Minute, routeHealthBlocked: make(map[string]time.Time),
	}
	return &ManagementRuntime{runtime: runtime}, nil
}

func (s *ManagementRuntime) SaveAdminLogicalModelStateRaw(actor *model.User, id string, raw json.RawMessage, sourceID string) (json.RawMessage, error) {
	if s == nil || s.runtime == nil {
		return nil, ErrRuntimeUnavailable
	}
	var req LogicalModelRequest
	if err := decodeRuntimeJSON(raw, &req); err != nil {
		return nil, err
	}
	req.SourceChannelModelID = sourceID
	item, err := s.runtime.saveAdminLogicalModel(actor, id, req)
	return runtimeJSON(item, err)
}

func (s *ManagementRuntime) DeleteAdminLogicalModel(actor *model.User, id string) error {
	if s == nil || s.runtime == nil {
		return ErrRuntimeUnavailable
	}
	return s.runtime.deleteAdminLogicalModel(actor, id)
}

// ResolveLogicalModelStateRaw uses the same catalog, defaults, capability match,
// health, priority, weighted selection and price tiers as task submission.
// Nil access retains the administrative migration's system-wide view.
func (s *ManagementRuntime) ResolveLogicalModelStateRaw(id string, raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.runtime == nil {
		return nil, ErrRuntimeUnavailable
	}
	intent, err := runtimeIntent(raw)
	if err != nil {
		return nil, err
	}
	item, err := s.runtime.resolveLogicalModel(nil, id, intent)
	if err != nil {
		return nil, err
	}
	return encodeRoutedState(item)
}
