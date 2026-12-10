package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/protocol"
	workflowtools "yingce/backend/internal/tools/workflow"
)

func (s *Service) UninstallPlugin(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if s.runtime == nil {
		return fmt.Errorf("插件运行时未初始化")
	}
	if err := s.ensurePaymentPluginCanBeRemoved(id); err != nil {
		return err
	}
	err := s.runtime.Uninstall(id)
	if err == nil {
		s.invalidateCatalog()
		s.refreshPaymentRegistry()
	}
	return err
}

func (s *Service) ensurePaymentPluginLifecycle(next protocol.Manifest) error {
	if s.store == nil || s.runtime == nil || len(next.Contributes.PaymentProviders) == 0 {
		return nil
	}
	current, exists := s.runtime.RecordSnapshot(next.Metadata.ID)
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
	count, err := s.store.ActivePaymentOrderCountForPlugin(currentManifest.Metadata.ID, currentManifest.Metadata.Version)
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", current.Metadata.ID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能升级", current.Metadata.ID, count)
	}
	return nil
}

func (s *Service) ensurePaymentPluginCanBeRemoved(id string) error {
	if s.store == nil || s.runtime == nil {
		return nil
	}
	record, exists := s.runtime.RecordSnapshot(strings.TrimSpace(id))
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
	count, err := s.store.ActivePaymentOrderCountForPlugin(manifest.Metadata.ID, "")
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", id, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能卸载", id, count)
	}
	return nil
}

func (s *Service) refreshPaymentRegistry() {
	if s == nil || s.runtime == nil || s.setPaymentRegistry == nil {
		return
	}
	if registry := s.runtime.PaymentRegistrySnapshot(); registry != nil {
		s.setPaymentRegistry(registry)
	}
}

func (s *Service) PaymentRegistrySnapshot() *payment.Registry {
	if s == nil || s.runtime == nil {
		return nil
	}
	return s.runtime.PaymentRegistrySnapshot()
}

func (s *Service) PaymentPluginState(pluginID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	state, err := s.pluginStateForUser(nil, pluginID, s.plugins())
	return state.PlatformAvailable, err
}

func (s *Service) PaymentPluginManifest(providerID string) (json.RawMessage, bool) {
	if s == nil {
		return nil, false
	}
	for _, plugin := range s.plugins() {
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
	if err := s.ready(); err != nil {
		return err
	}
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	if err := s.UninstallPlugin(id); err != nil {
		return err
	}
	if err := s.store.DeleteUserPluginStates(id); err != nil {
		return fmt.Errorf("清理用户插件状态：%w", err)
	}
	if err := s.store.DeletePluginPlatformState(id); err != nil {
		return fmt.Errorf("清理插件平台状态：%w", err)
	}
	return s.appendAdminAudit(actor, "plugin.uninstall", "plugin", id, "卸载自定义插件", nil)
}

func (s *Service) userChoice(actor *model.User, pluginID, scope string, runtimePlugin plugincenter.PluginView, hasRuntime bool) (bool, bool, error) {
	userEnabled := false
	userConfigured := false
	if scope == plugincenter.PluginScopeUser && actor != nil {
		if s.store != nil {
			userState, err := s.store.UserPluginState(actor.ID, pluginID)
			if err != nil {
				return false, false, fmt.Errorf("读取用户插件状态：%w", err)
			}
			if userState != nil {
				userEnabled, userConfigured = userState.Enabled, true
			}
		}
		// Preserve the old globally-enabled workflow behavior until each user
		// explicitly saves a personal choice. Other official applications were
		// already controlled by each user's local installation state.
		if !userConfigured {
			if pluginID == plugincenter.PluginMediaConversion || pluginID == plugincenter.PluginUserFeedback {
				userEnabled = true
			} else if hasRuntime && pluginID == workflowtools.WorkflowPluginRunningHub {
				userEnabled = runtimePlugin.Status == "enabled"
			}
		}
	}
	return userEnabled, userConfigured, nil
}

func (s *Service) ProtocolRegistry() *protocol.Registry { return s.protocolRegistry() }
func (s *Service) PluginState(actor *model.User, id string) (PluginStateView, error) {
	if err := s.ready(); err != nil {
		return PluginStateView{}, err
	}
	return s.pluginStateForUser(actor, id, s.plugins())
}
func (s *Service) PluginsRaw() (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return json.Marshal(s.plugins())
}
func (s *Service) PluginsForUserRaw(actor *model.User) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.pluginsForUser(actor)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Service) InstallPluginRaw(data []byte, name string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.installPlugin(data, name)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Service) InstallPluginForAdminRaw(actor *model.User, data []byte, name string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.installPluginForAdmin(actor, data, name)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Service) SetPluginEnabledRaw(id string, enabled bool) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.setPluginEnabled(id, enabled)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Service) EnsurePaymentPluginLifecycleRaw(raw json.RawMessage) error {
	if err := s.ready(); err != nil {
		return err
	}
	var next protocol.Manifest
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	return s.ensurePaymentPluginLifecycle(next)
}
func (s *Service) EnsurePaymentPluginCanBeRemoved(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.ensurePaymentPluginCanBeRemoved(id)
}
func (s *Service) PluginProviderCatalogRaw(scope, capability string, include bool) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return json.Marshal(plugincenter.ProviderCatalog(catalogReader{s}, scope, capability, include))
}

type catalogReader struct{ s *Service }

func (r catalogReader) Plugins() []plugincenter.PluginView   { return r.s.plugins() }
func (r catalogReader) ProtocolRegistry() *protocol.Registry { return r.s.ProtocolRegistry() }
