package application

import (
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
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

func (s *Service) PluginStatesForUser(actor *model.User) (map[string]PluginStateView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	items := s.plugins()
	result := make(map[string]PluginStateView, len(items)+len(plugincenter.OfficialApplicationPolicies))
	for _, pluginID := range plugincenter.KnownPluginIDs(items) {
		state, err := s.pluginStateForUser(actor, pluginID, items)
		if err != nil {
			return nil, err
		}
		result[pluginID] = state
	}
	return result, nil
}

func (s *Service) pluginStateForUser(actor *model.User, pluginID string, items []plugincenter.PluginView) (PluginStateView, error) {
	runtimePlugin, hasRuntime := plugincenter.RuntimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return PluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := plugincenter.PluginManagement(pluginID, source)
	platformAvailable := policy.Kind == plugincenter.PluginKindApplication
	if hasRuntime && (policy.ActivationScope == plugincenter.PluginScopeSystem || s.store == nil) {
		platformAvailable = runtimePlugin.Status == "enabled"
	}
	if s.store != nil {
		platformState, err := s.store.PluginPlatformState(pluginID)
		if err != nil {
			return PluginStateView{}, fmt.Errorf("读取插件平台状态：%w", err)
		}
		if platformState != nil {
			platformAvailable = platformState.Available
		}
	}

	userEnabled, userConfigured, err := s.userChoice(actor, pluginID, policy.ActivationScope, runtimePlugin, hasRuntime)
	if err != nil {
		return PluginStateView{}, err
	}
	effective := platformAvailable
	if policy.ActivationScope == plugincenter.PluginScopeUser {
		effective = platformAvailable && userEnabled
	}
	state := PluginStateView{
		PluginID: pluginID, PlatformAvailable: platformAvailable,
		UserEnabled: userEnabled, UserConfigured: userConfigured,
		EffectiveEnabled: effective,
		CanToggle:        policy.ActivationScope == plugincenter.PluginScopeUser && platformAvailable,
		CanConfigure:     policy.ConfigurationScope == plugincenter.PluginConfigurationUser && platformAvailable,
	}
	if !platformAvailable {
		state.BlockedReason = "管理员已停用该插件"
	} else if policy.ActivationScope == plugincenter.PluginScopeSystem {
		state.BlockedReason = "系统插件由管理员统一管理"
	}
	return state, nil
}

func (s *Service) SetUserPluginEnabled(actor *model.User, pluginID string, enabled bool) (PluginStateView, error) {
	if err := s.ready(); err != nil {
		return PluginStateView{}, err
	}
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return PluginStateView{}, kernel.Forbidden("请先登录")
	}
	items := s.plugins()
	current, err := s.pluginStateForUser(actor, pluginID, items)
	if err != nil {
		return PluginStateView{}, err
	}
	runtimePlugin, hasRuntime := plugincenter.RuntimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	}
	if plugincenter.PluginManagement(pluginID, source).ActivationScope != plugincenter.PluginScopeUser {
		return PluginStateView{}, kernel.Forbidden("系统插件只能由管理员统一管理")
	}
	if !current.PlatformAvailable {
		return PluginStateView{}, kernel.Forbidden("管理员已停用该插件")
	}
	if s.store == nil {
		return PluginStateView{}, fmt.Errorf("插件状态存储未初始化")
	}
	now := time.Now()
	state := &model.UserPluginState{ID: kernel.NewID(), UserID: actor.ID, PluginID: pluginID, Enabled: enabled, CreatedAt: now, UpdatedAt: now}
	if err := s.store.SaveUserPluginState(state); err != nil {
		return PluginStateView{}, fmt.Errorf("保存用户插件状态：%w", err)
	}
	return s.pluginStateForUser(actor, pluginID, items)
}

func (s *Service) AdminPluginStates(actor *model.User) (map[string]AdminPluginStateView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	states, err := s.PluginStatesForUser(actor)
	if err != nil {
		return nil, err
	}
	counts, err := s.store.EnabledPluginUserCounts()
	if err != nil {
		return nil, fmt.Errorf("统计插件启用用户数：%w", err)
	}
	result := make(map[string]AdminPluginStateView, len(states))
	for pluginID, state := range states {
		result[pluginID] = AdminPluginStateView{PluginStateView: state, EnabledUserCount: pluginUserCount(counts, pluginID)}
	}
	return result, nil
}

func (s *Service) SetPluginPlatformAvailability(actor *model.User, pluginID string, available bool) (AdminPluginStateView, error) {
	if err := s.ready(); err != nil {
		return AdminPluginStateView{}, err
	}
	if err := s.requireAdmin(actor); err != nil {
		return AdminPluginStateView{}, err
	}
	items := s.plugins()
	runtimePlugin, hasRuntime := plugincenter.RuntimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return AdminPluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := plugincenter.PluginManagement(pluginID, source)
	previousRuntimeEnabled := false
	runtimeChanged := false
	if policy.ActivationScope == plugincenter.PluginScopeSystem {
		if !hasRuntime {
			return AdminPluginStateView{}, fmt.Errorf("插件 %q 缺少运行时", pluginID)
		}
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := s.setPluginEnabled(pluginID, available); err != nil {
			return AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	}
	now := time.Now()
	platformState := &model.PluginPlatformState{PluginID: pluginID, Available: available, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.store.SavePluginPlatformState(platformState); err != nil {
		if runtimeChanged {
			_, _ = s.setPluginEnabled(pluginID, previousRuntimeEnabled)
		}
		return AdminPluginStateView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	detail := struct {
		Available bool   `json:"available"`
		Kind      string `json:"kind"`
		Origin    string `json:"origin"`
	}{available, policy.Kind, policy.Origin}
	if err := s.appendAdminAudit(actor, "plugin.availability.update", "plugin", pluginID, "更新插件平台可用状态", detail); err != nil {
		return AdminPluginStateView{}, err
	}
	states, err := s.AdminPluginStates(actor)
	if err != nil {
		return AdminPluginStateView{}, err
	}
	return states[pluginID], nil
}

func isKnownRuntimeOptionalPlugin(pluginID string) bool {
	if plugincenter.IsSystemSMSPluginID(pluginID) {
		return true
	}
	if _, known := plugincenter.OfficialApplicationPolicies[pluginID]; known {
		return true
	}
	_, known := plugincenter.SystemPaymentPolicies[pluginID]
	return known
}

func (s *Service) RequirePluginForUser(userID string, pluginID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	state, err := s.pluginStateForUser(&model.User{ID: strings.TrimSpace(userID)}, pluginID, s.plugins())
	if err != nil {
		return err
	}
	if !state.EffectiveEnabled {
		if state.BlockedReason != "" {
			return kernel.Forbidden(state.BlockedReason)
		}
		return kernel.Forbidden("插件未启用")
	}
	return nil
}

// Registry lookup reads the current snapshot on the single injected runtime.

func (s *Service) protocolRegistry() *protocol.Registry {
	if s.runtime != nil {
		if registry := s.runtime.RegistrySnapshot(); registry != nil {
			return registry
		}
	}
	return generation.LoadOfficialFallbackRegistry()
}

func (s *Service) plugins() []plugincenter.PluginView {
	if s.runtime == nil {
		return []plugincenter.PluginView{}
	}
	items := s.runtime.List()
	for index := range items {
		items[index].Management = plugincenter.PluginManagementFromView(items[index])
	}
	return items
}

func (s *Service) pluginsForUser(actor *model.User) ([]plugincenter.PluginView, error) {
	items := s.plugins()
	if actor != nil && actor.Role == model.UserRoleAdmin {
		return items, nil
	}
	visible, err := s.featureEnabled()
	if err != nil {
		return nil, err
	}
	if visible {
		return items, nil
	}
	filtered := make([]plugincenter.PluginView, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == plugincenter.PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) installPlugin(data []byte, fileName string) (plugincenter.PluginView, error) {
	if s.runtime == nil {
		return plugincenter.PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	if err := s.ensurePaymentPluginLifecycle(parsed.Manifest); err != nil {
		return plugincenter.PluginView{}, err
	}
	plugin, err := s.runtime.Install(data, fileName)
	if err == nil {
		s.invalidateCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func (s *Service) installPluginForAdmin(actor *model.User, data []byte, fileName string) (plugincenter.PluginView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return plugincenter.PluginView{}, err
	}
	parsed, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	if _, reserved := plugincenter.OfficialApplicationPolicies[parsed.Manifest.Metadata.ID]; reserved {
		return plugincenter.PluginView{}, fmt.Errorf("插件 ID %q 由官方应用保留", parsed.Manifest.Metadata.ID)
	}
	if _, reserved := plugincenter.SystemPaymentPolicies[parsed.Manifest.Metadata.ID]; reserved && !plugincenter.IsPaymentPluginManifest(parsed.Manifest) {
		return plugincenter.PluginView{}, fmt.Errorf("插件 ID %q 由系统支付插件保留", parsed.Manifest.Metadata.ID)
	}
	plugin, err := s.installPlugin(data, fileName)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	plugin.Management = plugincenter.PluginManagementFromView(plugin)
	now := time.Now()
	state := &model.PluginPlatformState{PluginID: plugin.Manifest.ID, Available: plugin.Status == "enabled", UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.store.SavePluginPlatformState(state); err != nil {
		return plugincenter.PluginView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	detail := struct {
		FileName string `json:"fileName"`
		SHA256   string `json:"sha256"`
	}{fileName, plugin.SHA256}
	if err := s.appendAdminAudit(actor, "plugin.install", "plugin", plugin.Manifest.ID, "安装自定义插件", detail); err != nil {
		return plugincenter.PluginView{}, err
	}
	return plugin, nil
}

func (s *Service) PluginPackage(id string) ([]byte, string, error) {
	if err := s.ready(); err != nil {
		return nil, "", err
	}
	if s.runtime == nil {
		return nil, "", fmt.Errorf("插件运行时未初始化")
	}
	return s.runtime.Package(id)
}

func (s *Service) setPluginEnabled(id string, enabled bool) (plugincenter.PluginView, error) {
	if s.runtime == nil {
		return plugincenter.PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	plugin, err := s.runtime.SetEnabled(id, enabled)
	if err == nil {
		s.invalidateCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func pluginUserCount(rows []UserCount, id string) int64 {
	for _, r := range rows {
		if r.PluginID == id {
			return r.Count
		}
	}
	return 0
}
