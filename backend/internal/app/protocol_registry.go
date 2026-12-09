package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/plugincenter"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
)

type PluginProviderCatalogItem struct {
	ID                string                      `json:"id"`
	Version           string                      `json:"version"`
	Name              string                      `json:"name"`
	Vendor            string                      `json:"vendor"`
	Categories        []protocol.Capability       `json:"categories"`
	Scopes            []protocol.Surface          `json:"scopes"`
	Kind              protocol.ProviderKind       `json:"kind,omitempty"`
	Create            string                      `json:"create,omitempty"`
	Poll              string                      `json:"poll,omitempty"`
	ContentType       string                      `json:"contentType,omitempty"`
	BaseURL           string                      `json:"baseUrl,omitempty"`
	Enabled           bool                        `json:"enabled"`
	UnavailableReason string                      `json:"unavailableReason,omitempty"`
	Parameters        []protocol.Parameter        `json:"parameters,omitempty"`
	ImageParameters   []protocol.ImageParameter   `json:"imageParameters,omitempty"`
	Workflows         []protocol.ManifestWorkflow `json:"workflows,omitempty"`
	TextWire          string                      `json:"textWire,omitempty"`
	RequiresSecretKey bool                        `json:"requiresSecretKey,omitempty"`
}

// PluginProviderCatalog projects provider and workflow contributions from the
// unified plugin registry for channel and creation settings.
func (s *Service) PluginProviderCatalog(scope, capability string, includeUnavailable bool) []PluginProviderCatalogItem {
	wantScope := protocol.Surface(strings.TrimSpace(scope))
	wantCapability := protocol.Capability(strings.TrimSpace(capability))
	items := make([]PluginProviderCatalogItem, 0)
	for _, plugin := range s.Plugins() {
		for _, provider := range plugin.Manifest.Contributes.Providers {
			if !containsPluginSurface(provider.Scopes, wantScope) || (wantCapability != "" && !containsPluginCapability(provider.Capabilities, wantCapability)) {
				continue
			}
			item := PluginProviderCatalogItem{ID: provider.ID, Version: plugin.Manifest.Version, Name: provider.Label, Vendor: plugin.Manifest.Author, Categories: provider.Capabilities, Scopes: provider.Scopes, BaseURL: provider.BaseURL, Enabled: plugin.Status == "enabled", UnavailableReason: plugin.Error, Parameters: provider.Parameters, Workflows: workflowsForProvider(plugin.Manifest.Contributes.Workflows, provider.ID)}
			item.Create, item.Poll, item.ContentType = operationSummary(provider.Create), operationSummaryPtr(provider.Poll), provider.Create.ContentType
			item.ImageParameters = provider.ImageParameters
			item.Kind = provider.Kind
			// The registry metadata is the canonical provider projection. This keeps
			// host-backed dispatch paths out of every user-facing catalog consumer.
			if adapter, ok := canonicalProviderAdapter(s.protocolRegistry(), provider.ID); ok {
				metadata := adapter.Metadata()
				item.Create, item.Poll, item.ContentType = metadata.Create, metadata.Poll, metadata.ContentType
				item.TextWire = metadata.TextWire
			}
			// 是否需要第二把密钥只看插件 auth 声明（只下发布尔值，不下发字段名或密钥）。
			item.RequiresSecretKey = protocolAuthUsesSecretKey(provider.Auth)
			if includeUnavailable || item.Enabled {
				items = append(items, item)
			}
		}
	}
	return items
}

func canonicalProviderAdapter(registry *protocol.Registry, id string) (protocol.Adapter, bool) {
	return registry.Resolve(id)
}

func containsPluginSurface(items []protocol.Surface, want protocol.Surface) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
func containsPluginCapability(items []protocol.Capability, want protocol.Capability) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
func workflowsForProvider(items []protocol.ManifestWorkflow, providerID string) []protocol.ManifestWorkflow {
	result := make([]protocol.ManifestWorkflow, 0)
	for _, item := range items {
		if item.ProviderID == providerID {
			result = append(result, item)
		}
	}
	return result
}
func operationSummary(operation protocol.ManifestOperation) string {
	path := strings.ReplaceAll(operation.Path, "{{model}}", "{model}")
	path = strings.ReplaceAll(path, "{{taskId}}", "{task_id}")
	return strings.ToUpper(operation.Method) + " " + path
}

func operationSummaryPtr(operation *protocol.ManifestOperation) string {
	if operation == nil {
		return ""
	}
	return operationSummary(*operation)
}

func (s *Service) protocolRegistry() *protocol.Registry {
	if s.pluginRuntime != nil {
		if registry := s.pluginRuntime.RegistrySnapshot(); registry != nil {
			return registry
		}
	}
	return generation.LoadOfficialFallbackRegistry()
}

func (s *Service) protocolMetadata(id string) (protocol.Metadata, bool) {
	adapter, ok := s.protocolRegistry().Resolve(strings.TrimSpace(id))
	if !ok {
		return protocol.Metadata{}, false
	}
	return adapter.Metadata(), true
}

func (s *Service) channelProtocolMetadata(id string) (protocol.Metadata, bool) {
	return s.protocolMetadata(id)
}

func (s *Service) canonicalProtocolID(id string) (string, bool) {
	adapter, ok := s.protocolRegistry().Resolve(strings.TrimSpace(id))
	if !ok {
		return "", false
	}
	return adapter.Metadata().ID, true
}

func (s *Service) protocolIsSelectable(id string) bool {
	metadata, ok := s.channelProtocolMetadata(id)
	return ok && metadata.Enabled && metadata.UnavailableReason == ""
}

func (s *Service) Plugins() []PluginView {
	if s.pluginRuntime == nil {
		return []PluginView{}
	}
	items := s.pluginRuntime.List()
	for index := range items {
		items[index].Management = pluginManagementFromView(items[index])
	}
	return items
}

// PluginsForUser keeps the plugin center response aligned with the public
// feature switch. Administrators must still be able to inspect and recover
// bundled plugins even when ordinary users cannot see them.
func (s *Service) PluginsForUser(actor *model.User) ([]PluginView, error) {
	items := s.Plugins()
	if actor != nil && actor.Role == model.UserRoleAdmin {
		return items, nil
	}
	visible, err := s.Platform().FeatureEnabled(FeatureSystemPlugins)
	if err != nil {
		return nil, err
	}
	if visible {
		return items, nil
	}
	filtered := make([]PluginView, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) InstallPlugin(data []byte, fileName string) (PluginView, error) {
	if s.pluginRuntime == nil {
		return PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return PluginView{}, err
	}
	if err := s.ensurePaymentPluginLifecycle(parsed.Manifest); err != nil {
		return PluginView{}, err
	}
	plugin, err := s.pluginRuntime.Install(data, fileName)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func (s *Service) InstallPluginForAdmin(actor *model.User, data []byte, fileName string) (PluginView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return PluginView{}, err
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return PluginView{}, err
	}
	if _, reserved := officialApplicationPolicies[parsed.Manifest.Metadata.ID]; reserved {
		return PluginView{}, fmt.Errorf("插件 ID %q 由官方应用保留", parsed.Manifest.Metadata.ID)
	}
	if _, reserved := systemPaymentPolicies[parsed.Manifest.Metadata.ID]; reserved && !isPaymentPluginManifest(parsed.Manifest) {
		return PluginView{}, fmt.Errorf("插件 ID %q 由系统支付插件保留", parsed.Manifest.Metadata.ID)
	}
	plugin, err := s.InstallPlugin(data, fileName)
	if err != nil {
		return PluginView{}, err
	}
	plugin.Management = pluginManagementFromView(plugin)
	now := time.Now()
	state := &model.PluginPlatformState{PluginID: plugin.Manifest.ID, Available: plugin.Status == "enabled", UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.SavePluginPlatformState(state); err != nil {
		return PluginView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	if err := s.appendAdminAudit(actor, "plugin.install", "plugin", plugin.Manifest.ID, "安装自定义插件", map[string]any{"fileName": fileName, "sha256": plugin.SHA256}); err != nil {
		return PluginView{}, err
	}
	return plugin, nil
}

func (s *Service) PluginPackage(id string) ([]byte, string, error) {
	if s.pluginRuntime == nil {
		return nil, "", fmt.Errorf("插件运行时未初始化")
	}
	return s.pluginRuntime.Package(id)
}

func (s *Service) SetPluginEnabled(id string, enabled bool) (PluginView, error) {
	if s.pluginRuntime == nil {
		return PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	plugin, err := s.pluginRuntime.SetEnabled(id, enabled)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func (s *Service) UninstallPlugin(id string) error {
	if s.pluginRuntime == nil {
		return fmt.Errorf("插件运行时未初始化")
	}
	if err := s.ensurePaymentPluginCanBeRemoved(id); err != nil {
		return err
	}
	err := s.pluginRuntime.Uninstall(id)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return err
}

func (s *Service) ensurePaymentPluginLifecycle(next protocol.Manifest) error {
	if s.repo == nil || s.pluginRuntime == nil || len(next.Contributes.PaymentProviders) == 0 {
		return nil
	}
	current, exists := s.pluginRuntime.RecordSnapshot(next.Metadata.ID)
	if !exists {
		return nil
	}
	var currentManifest protocol.Manifest
	if err := json.Unmarshal(current.Raw, &currentManifest); err != nil {
		return fmt.Errorf("读取现有插件 %q：%w", next.Metadata.ID, err)
	}
	if len(currentManifest.Contributes.PaymentProviders) == 0 || strings.TrimSpace(currentManifest.Metadata.Version) == strings.TrimSpace(next.Metadata.Version) {
		return nil
	}
	count, err := s.repo.ActivePaymentOrderCountForPlugin(currentManifest.Metadata.ID, currentManifest.Metadata.Version)
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", current.Metadata.ID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能升级", current.Metadata.ID, count)
	}
	return nil
}

func (s *Service) ensurePaymentPluginCanBeRemoved(id string) error {
	if s.repo == nil || s.pluginRuntime == nil {
		return nil
	}
	record, exists := s.pluginRuntime.RecordSnapshot(strings.TrimSpace(id))
	if !exists {
		return nil
	}
	var manifest protocol.Manifest
	if err := json.Unmarshal(record.Raw, &manifest); err != nil {
		return fmt.Errorf("读取插件 %q：%w", id, err)
	}
	if len(manifest.Contributes.PaymentProviders) == 0 {
		return nil
	}
	count, err := s.repo.ActivePaymentOrderCountForPlugin(manifest.Metadata.ID, "")
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", id, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能卸载", id, count)
	}
	return nil
}

func (s *Service) refreshPaymentRegistry() {
	if s == nil || s.pluginRuntime == nil || s.PaymentApplication == nil {
		return
	}
	if registry := s.pluginRuntime.PaymentRegistrySnapshot(); registry != nil {
		s.PaymentApplication.SetRegistry(registry)
	}
}

// PaymentRegistrySnapshot returns the plugin runtime's immutable payment catalog.
func (s *Service) PaymentRegistrySnapshot() *payment.Registry {
	if s == nil || s.pluginRuntime == nil {
		return nil
	}
	return s.pluginRuntime.PaymentRegistrySnapshot()
}

// PaymentPluginState exposes only the platform availability used by payment.
func (s *Service) PaymentPluginState(pluginID string) (bool, error) {
	if s == nil {
		return false, fmt.Errorf("支付插件状态不可用")
	}
	state, err := s.pluginStateForUser(nil, pluginID, s.Plugins())
	return state.PlatformAvailable, err
}

// PaymentPluginManifest serializes catalog data at the domain boundary.
func (s *Service) PaymentPluginManifest(providerID string) (json.RawMessage, bool) {
	if s == nil {
		return nil, false
	}
	for _, plugin := range s.Plugins() {
		for _, contribution := range plugin.Manifest.Contributes.PaymentProviders {
			if contribution.ID != strings.TrimSpace(providerID) {
				continue
			}
			manifest := protocol.Manifest{
				APIVersion: plugin.Manifest.APIVersion,
				Metadata:   protocol.Metadata{ID: plugin.Manifest.ID, Version: plugin.Manifest.Version, Name: plugin.Manifest.Name, Vendor: plugin.Manifest.Author, Description: plugin.Manifest.Description, Documentation: plugin.Manifest.Documentation},
				Surfaces:   plugin.Manifest.Surfaces, Runtime: plugin.Manifest.Runtime,
				Permissions: plugin.Manifest.Permissions, Configuration: plugin.Manifest.Configuration, Contributes: plugin.Manifest.Contributes,
			}
			raw, err := json.Marshal(manifest)
			return raw, err == nil
		}
	}
	return nil, false
}

func (s *Service) UninstallPluginForAdmin(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if err := s.UninstallPlugin(id); err != nil {
		return err
	}
	if err := s.repo.DeleteUserPluginStates(id); err != nil {
		return fmt.Errorf("清理用户插件状态：%w", err)
	}
	if err := s.repo.DeletePluginPlatformState(id); err != nil {
		return fmt.Errorf("清理插件平台状态：%w", err)
	}
	return s.appendAdminAudit(actor, "plugin.uninstall", "plugin", id, "卸载自定义插件", nil)
}

type PluginView = plugincenter.PluginView
type PluginManifestView = plugincenter.PluginManifestView
type pluginRuntime = plugincenter.Runtime
type pluginRecord = plugincenter.Record
type pluginRegistryRecord = plugincenter.RegistryRecord

const paymentRuntimeReadyFile = ".ready"

var (
	newPluginRuntime                     = plugincenter.New
	officialPluginPackageDir             = plugincenter.OfficialPluginPackageDir
	materializePaymentBackend            = plugincenter.MaterializePaymentBackend
	materializePaymentBackendFromPackage = plugincenter.MaterializePaymentBackendFromPackage
	pluginHash                           = plugincenter.PackageHash
	isPaymentPluginManifest              = plugincenter.IsPaymentPluginManifest
)
