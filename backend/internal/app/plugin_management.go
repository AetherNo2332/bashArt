package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/protocol"
)

type PluginStateView struct {
	PluginID          string `json:"pluginId"`
	PlatformAvailable bool   `json:"platformAvailable"`
	UserEnabled       bool   `json:"userEnabled"`
	UserConfigured    bool   `json:"userConfigured"`
	EffectiveEnabled  bool   `json:"effectiveEnabled"`
	CanToggle         bool   `json:"canToggle"`
	CanConfigure      bool   `json:"canConfigure"`
	BlockedReason     string `json:"blockedReason,omitempty"`
}

type AdminPluginStateView struct {
	PluginStateView
	EnabledUserCount int64 `json:"enabledUserCount"`
}

type PluginManagementView = plugincenter.PluginManagementView

const (
	PluginEagleAssetConnector = plugincenter.PluginEagleAssetConnector
	PluginPromptOptimizer     = plugincenter.PluginPromptOptimizer
	PluginPortraitClearance   = plugincenter.PluginPortraitClearance
	PluginAIArtCritique       = plugincenter.PluginAIArtCritique
	PluginMediaConversion     = plugincenter.PluginMediaConversion
	PluginEditorShell         = plugincenter.PluginEditorShell
	PluginUserFeedback        = plugincenter.PluginUserFeedback
	PluginOriginOfficial      = plugincenter.PluginOriginOfficial
	PluginOriginSystem        = plugincenter.PluginOriginSystem
	PluginOriginUploaded      = plugincenter.PluginOriginUploaded
	PluginKindProtocol        = plugincenter.PluginKindProtocol
	PluginKindApplication     = plugincenter.PluginKindApplication
	PluginKindPayment         = plugincenter.PluginKindPayment
	PluginKindSMS             = plugincenter.PluginKindSMS
	PluginScopeSystem         = plugincenter.PluginScopeSystem
	PluginScopeUser           = plugincenter.PluginScopeUser
	PluginConfigurationNone   = plugincenter.PluginConfigurationNone
	PluginConfigurationSystem = plugincenter.PluginConfigurationSystem
	PluginConfigurationUser   = plugincenter.PluginConfigurationUser
)

var (
	officialApplicationPolicies = plugincenter.OfficialApplicationPolicies
	systemPaymentPolicies       = plugincenter.SystemPaymentPolicies
	systemSMSPolicies           = plugincenter.SystemSMSPolicies
	pluginManagementFromView    = plugincenter.PluginManagementFromView
	pluginManagement            = plugincenter.PluginManagement
	knownPluginIDs              = plugincenter.KnownPluginIDs
	runtimePluginByID           = plugincenter.RuntimePluginByID
	isSystemSMSPluginID         = plugincenter.IsSystemSMSPluginID
)

func (s *Service) PluginStatesForUser(actor *model.User) (map[string]PluginStateView, error) {
	items := s.Plugins()
	result := make(map[string]PluginStateView, len(items)+len(officialApplicationPolicies))
	for _, pluginID := range knownPluginIDs(items) {
		state, err := s.pluginStateForUser(actor, pluginID, items)
		if err != nil {
			return nil, err
		}
		result[pluginID] = state
	}
	return result, nil
}

func (s *Service) pluginStateForUser(actor *model.User, pluginID string, items []plugincenter.PluginView) (PluginStateView, error) {
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return PluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := pluginManagement(pluginID, source)
	platformAvailable := policy.Kind == PluginKindApplication
	if hasRuntime && (policy.ActivationScope == PluginScopeSystem || s.repo == nil) {
		platformAvailable = runtimePlugin.Status == "enabled"
	}
	if s.repo != nil {
		platformState, err := s.repo.PluginPlatformState(pluginID)
		if err != nil {
			return PluginStateView{}, fmt.Errorf("读取插件平台状态：%w", err)
		}
		if platformState != nil {
			platformAvailable = platformState.Available
		}
	}

	userEnabled := false
	userConfigured := false
	if policy.ActivationScope == PluginScopeUser && actor != nil {
		if s.repo != nil {
			userState, err := s.repo.UserPluginState(actor.ID, pluginID)
			if err != nil {
				return PluginStateView{}, fmt.Errorf("读取用户插件状态：%w", err)
			}
			if userState != nil {
				userEnabled, userConfigured = userState.Enabled, true
			}
		}
		// Preserve the old globally-enabled workflow behavior until each user
		// explicitly saves a personal choice. Other official applications were
		// already controlled by each user's local installation state.
		if !userConfigured {
			if pluginID == PluginMediaConversion || pluginID == PluginUserFeedback {
				userEnabled = true
			} else if hasRuntime && pluginID == WorkflowPluginRunningHub {
				userEnabled = runtimePlugin.Status == "enabled"
			}
		}
	}
	effective := platformAvailable
	if policy.ActivationScope == PluginScopeUser {
		effective = platformAvailable && userEnabled
	}
	state := PluginStateView{
		PluginID: pluginID, PlatformAvailable: platformAvailable,
		UserEnabled: userEnabled, UserConfigured: userConfigured,
		EffectiveEnabled: effective,
		CanToggle:        policy.ActivationScope == PluginScopeUser && platformAvailable,
		CanConfigure:     policy.ConfigurationScope == PluginConfigurationUser && platformAvailable,
	}
	if !platformAvailable {
		state.BlockedReason = "管理员已停用该插件"
	} else if policy.ActivationScope == PluginScopeSystem {
		state.BlockedReason = "系统插件由管理员统一管理"
	}
	return state, nil
}

func (s *Service) SetUserPluginEnabled(actor *model.User, pluginID string, enabled bool) (PluginStateView, error) {
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return PluginStateView{}, Forbidden("请先登录")
	}
	items := s.Plugins()
	current, err := s.pluginStateForUser(actor, pluginID, items)
	if err != nil {
		return PluginStateView{}, err
	}
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	}
	if pluginManagement(pluginID, source).ActivationScope != PluginScopeUser {
		return PluginStateView{}, Forbidden("系统插件只能由管理员统一管理")
	}
	if !current.PlatformAvailable {
		return PluginStateView{}, Forbidden("管理员已停用该插件")
	}
	if s.repo == nil {
		return PluginStateView{}, fmt.Errorf("插件状态存储未初始化")
	}
	now := time.Now()
	state := &model.UserPluginState{ID: newID(), UserID: actor.ID, PluginID: pluginID, Enabled: enabled, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.SaveUserPluginState(state); err != nil {
		return PluginStateView{}, fmt.Errorf("保存用户插件状态：%w", err)
	}
	return s.pluginStateForUser(actor, pluginID, items)
}

func (s *Service) AdminPluginStates(actor *model.User) (map[string]AdminPluginStateView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	states, err := s.PluginStatesForUser(actor)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.EnabledPluginUserCounts()
	if err != nil {
		return nil, fmt.Errorf("统计插件启用用户数：%w", err)
	}
	result := make(map[string]AdminPluginStateView, len(states))
	for pluginID, state := range states {
		result[pluginID] = AdminPluginStateView{PluginStateView: state, EnabledUserCount: counts[pluginID]}
	}
	return result, nil
}

func (s *Service) SetPluginPlatformAvailability(actor *model.User, pluginID string, available bool) (AdminPluginStateView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return AdminPluginStateView{}, err
	}
	items := s.Plugins()
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return AdminPluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := pluginManagement(pluginID, source)
	previousRuntimeEnabled := false
	runtimeChanged := false
	if policy.ActivationScope == PluginScopeSystem {
		if !hasRuntime {
			return AdminPluginStateView{}, fmt.Errorf("插件 %q 缺少运行时", pluginID)
		}
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := s.SetPluginEnabled(pluginID, available); err != nil {
			return AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	}
	now := time.Now()
	platformState := &model.PluginPlatformState{PluginID: pluginID, Available: available, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.SavePluginPlatformState(platformState); err != nil {
		if runtimeChanged {
			_, _ = s.SetPluginEnabled(pluginID, previousRuntimeEnabled)
		}
		return AdminPluginStateView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	if err := s.appendAdminAudit(actor, "plugin.availability.update", "plugin", pluginID, "更新插件平台可用状态", map[string]any{"available": available, "kind": policy.Kind, "origin": policy.Origin}); err != nil {
		return AdminPluginStateView{}, err
	}
	states, err := s.AdminPluginStates(actor)
	if err != nil {
		return AdminPluginStateView{}, err
	}
	return states[pluginID], nil
}

func isKnownRuntimeOptionalPlugin(pluginID string) bool {
	if isSystemSMSPluginID(pluginID) {
		return true
	}
	if _, known := officialApplicationPolicies[pluginID]; known {
		return true
	}
	_, known := systemPaymentPolicies[pluginID]
	return known
}

func (s *Service) RequirePluginForUser(userID string, pluginID string) error {
	state, err := s.pluginStateForUser(&model.User{ID: strings.TrimSpace(userID)}, pluginID, s.Plugins())
	if err != nil {
		return err
	}
	if !state.EffectiveEnabled {
		if state.BlockedReason != "" {
			return Forbidden(state.BlockedReason)
		}
		return Forbidden("插件未启用")
	}
	return nil
}

// Paste into main-owned existing app host; merge imports, do not create app file.
// Imports: encoding/json, fmt, strings, time; internal/generation, model, payment, protocol, plugincenter.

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

func (s *Service) Plugins() []plugincenter.PluginView {
	if s.pluginRuntime == nil {
		return []plugincenter.PluginView{}
	}
	items := s.pluginRuntime.List()
	for index := range items {
		items[index].Management = pluginManagementFromView(items[index])
	}
	return items
}

func (s *Service) PluginsForUser(actor *model.User) ([]plugincenter.PluginView, error) {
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
	filtered := make([]plugincenter.PluginView, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) InstallPlugin(data []byte, fileName string) (plugincenter.PluginView, error) {
	if s.pluginRuntime == nil {
		return plugincenter.PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	if err := s.ensurePaymentPluginLifecycle(parsed.Manifest); err != nil {
		return plugincenter.PluginView{}, err
	}
	plugin, err := s.pluginRuntime.Install(data, fileName)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func (s *Service) InstallPluginForAdmin(actor *model.User, data []byte, fileName string) (plugincenter.PluginView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return plugincenter.PluginView{}, err
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	if _, reserved := officialApplicationPolicies[parsed.Manifest.Metadata.ID]; reserved {
		return plugincenter.PluginView{}, fmt.Errorf("插件 ID %q 由官方应用保留", parsed.Manifest.Metadata.ID)
	}
	if _, reserved := systemPaymentPolicies[parsed.Manifest.Metadata.ID]; reserved && !isPaymentPluginManifest(parsed.Manifest) {
		return plugincenter.PluginView{}, fmt.Errorf("插件 ID %q 由系统支付插件保留", parsed.Manifest.Metadata.ID)
	}
	plugin, err := s.InstallPlugin(data, fileName)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	plugin.Management = pluginManagementFromView(plugin)
	now := time.Now()
	state := &model.PluginPlatformState{PluginID: plugin.Manifest.ID, Available: plugin.Status == "enabled", UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.SavePluginPlatformState(state); err != nil {
		return plugincenter.PluginView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	if err := s.appendAdminAudit(actor, "plugin.install", "plugin", plugin.Manifest.ID, "安装自定义插件", map[string]any{"fileName": fileName, "sha256": plugin.SHA256}); err != nil {
		return plugincenter.PluginView{}, err
	}
	return plugin, nil
}

func (s *Service) PluginPackage(id string) ([]byte, string, error) {
	if s.pluginRuntime == nil {
		return nil, "", fmt.Errorf("插件运行时未初始化")
	}
	return s.pluginRuntime.Package(id)
}

func (s *Service) SetPluginEnabled(id string, enabled bool) (plugincenter.PluginView, error) {
	if s.pluginRuntime == nil {
		return plugincenter.PluginView{}, fmt.Errorf("插件运行时未初始化")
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

func (s *Service) PaymentRegistrySnapshot() *payment.Registry {
	if s == nil || s.pluginRuntime == nil {
		return nil
	}
	return s.pluginRuntime.PaymentRegistrySnapshot()
}

func (s *Service) PaymentPluginState(pluginID string) (bool, error) {
	if s == nil {
		return false, fmt.Errorf("支付插件状态不可用")
	}
	state, err := s.pluginStateForUser(nil, pluginID, s.Plugins())
	return state.PlatformAvailable, err
}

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

// Public getter implements protocol.ProtocolRegistryPort. Call for each use;
// PluginRuntime publishes a replacement registry on mutation.
func (s *Service) ProtocolRegistry() *protocol.Registry {
	if s == nil {
		return nil
	}
	return s.protocolRegistry()
}

type PluginProviderCatalogItem = plugincenter.ProviderCatalogItem

func (s *Service) PluginProviderCatalog(scope, capability string, includeUnavailable bool) []plugincenter.ProviderCatalogItem {
	return plugincenter.ProviderCatalog(s, scope, capability, includeUnavailable)
}
