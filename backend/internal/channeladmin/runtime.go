package channeladmin

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// Runtime extends the existing owner without creating another legacy service or
// another route catalog. Legacy is the same instance supplied at construction.
type Runtime struct {
	*Service
	Legacy *Service
	repo   *runtimeStore
	ports  RuntimeDependencies
}

func NewRuntime(legacy *Service, deps RuntimeDependencies) (*Runtime, error) {
	if legacy == nil || legacy.repo == nil {
		return nil, ErrRuntimeUnavailable
	}
	if legacy.deps.EncryptSecret == nil || legacy.deps.DecryptSecret == nil || legacy.deps.RuntimePolicy == nil || legacy.deps.StorageUsage == nil || legacy.deps.SanitizeTaskNote == nil {
		return nil, ErrRuntimeUnavailable
	}
	for _, port := range []any{deps.ScreenSpec, deps.Pricing, deps.Store, deps.Registry, deps.Routes, deps.ModelTests, deps.Catalog} {
		if nilRuntimePort(port) {
			return nil, ErrRuntimeUnavailable
		}
	}
	if deps.Registry.ProtocolRegistry() == nil {
		return nil, ErrRuntimeUnavailable
	}
	runtime := &Runtime{Service: legacy, Legacy: legacy, repo: &runtimeStore{port: deps.Store}, ports: deps}
	legacy.deps.ProtocolRegistry = deps.Registry.ProtocolRegistry
	legacy.deps.InvalidateRouteCatalog = deps.Routes.InvalidateRouteCatalog
	legacy.deps.DecodeCapability = DecodeModelCapabilityConfig
	legacy.deps.NormalizeCapabilityForModel = runtime.normalizeModelCapabilityConfigForModel
	legacy.deps.NormalizePriceTiers = runtime.normalizeChannelModelPriceTiers
	legacy.deps.ApplyPriceTierSummary = runtime.applyChannelModelPriceTierSummary
	legacy.deps.ValidateTierCapabilities = runtime.validateChannelModelTierCapabilities
	legacy.deps.ApplyReferenceVideoBilling = applyChannelModelReferenceVideoBilling
	return runtime, nil
}

func (s *Runtime) protocolRegistry() *protocol.Registry {
	if s == nil || nilRuntimePort(s.ports.Registry) {
		return nil
	}
	return s.ports.Registry.ProtocolRegistry()
}

func (s *Runtime) invalidateRouteCatalog() { s.ports.Routes.InvalidateRouteCatalog() }

func (s *Runtime) RequireAdmin(actor *model.User) error {
	if err := RequireAdmin(actor); err != nil {
		return err
	}
	if s == nil || s.repo == nil || s.Legacy == nil {
		return ErrRuntimeUnavailable
	}
	return nil
}

func (s *Runtime) AdminSystemChannelPage(actor *model.User, query AdminListQuery) (*ChannelPage, error) {
	if s == nil || s.Legacy == nil {
		return nil, ErrRuntimeUnavailable
	}
	return s.Legacy.AdminSystemChannelPage(actor, query.Keyword, query.Status, query.Page, query.Limit)
}

func (s *Runtime) normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	registry := s.protocolRegistry()
	if registry == nil {
		return "", "", "", "", ErrRuntimeUnavailable
	}
	return NormalizeChannelModelContractWithRegistry(registry, channel, req)
}

func (s *Runtime) adminSystemChannel(id string) (*model.ModelChannel, error) {
	return s.Legacy.AdminSystemChannel(id)
}
