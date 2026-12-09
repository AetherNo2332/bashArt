package payment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func (s *AppService) PaymentNotificationResponse(providerID string, success bool) (int, string, string) {
	return NotificationResponseForWithRegistry(s.RegistrySnapshot(), providerID, success, http.StatusInternalServerError)
}

func (s *AppService) PaymentNotificationFailureResponse(providerID string, status int) (int, string, string) {
	return NotificationResponseForWithRegistry(s.RegistrySnapshot(), providerID, false, status)
}

func PaymentNotificationResponseFor(providerID string, success bool, failureStatus int) (int, string, string) {
	registry, _ := NewRegistry()
	return NotificationResponseForWithRegistry(registry, providerID, success, failureStatus)
}

func (s *AppService) PaymentProviders(actor *model.User) ([]PaymentProviderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	items := make([]PaymentProviderView, 0)
	for _, descriptor := range s.RegistrySnapshot().Descriptors() {
		view, config, err := s.paymentProviderView(descriptor)
		if err != nil {
			return nil, err
		}
		if !view.Enabled || !view.Configured || config == nil {
			continue
		}
		values, err := s.decryptPaymentConfig(config)
		if err != nil {
			return nil, err
		}
		options, err := s.paymentProviderOptions(descriptor.ID, values)
		if err != nil {
			// 保存时已严格校验；读到无效配置（如手工改库）时只隐藏该渠道，不影响其他渠道充值。
			continue
		}
		view.SettlementCurrency, view.Methods = options.SettlementCurrency, options.Methods
		items = append(items, view)
	}
	return items, nil
}

func (s *AppService) paymentProviderOptions(providerID string, values Config) (ProviderOptions, error) {
	manifest, ok := s.paymentManifestForProvider(providerID)
	return ResolveProviderOptions(providerID, values, manifest, ok)
}

func (s *AppService) AdminPaymentProviders(actor *model.User) ([]AdminPaymentProviderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	items := make([]AdminPaymentProviderView, 0)
	for _, descriptor := range s.RegistrySnapshot().Descriptors() {
		base, config, err := s.paymentProviderView(descriptor)
		if err != nil {
			return nil, err
		}
		manifest, _ := s.paymentManifestForProvider(descriptor.ID)
		configFields, err := json.Marshal(manifest.Configuration.Fields)
		if err != nil {
			return nil, err
		}
		view := AdminPaymentProviderView{PaymentProviderView: base, Values: map[string]string{}, SecretConfigured: map[string]bool{}, ConfigFields: configFields}
		if config != nil {
			values, err := s.decryptPaymentConfig(config)
			if err != nil {
				return nil, err
			}
			view.ConfigID = config.ID
			view.ConfigEnabled = config.Enabled
			view.Version = config.Version
			view.UpdatedAt = &config.CreatedAt
			for _, field := range manifest.Configuration.Fields {
				if field.Secret {
					view.SecretConfigured[field.Name] = strings.TrimSpace(values[field.Name]) != ""
					continue
				}
				view.Values[field.Name] = values[field.Name]
			}
		}
		items = append(items, view)
	}
	return items, nil
}

func (s *AppService) UpdatePaymentProviderConfig(actor *model.User, providerID string, request UpdatePaymentProviderConfigRequest) (*AdminPaymentProviderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	provider, ok := s.RegistrySnapshot().Get(providerID)
	if !ok {
		return nil, kernel.BadAuthRequest("未知支付渠道")
	}
	descriptor := provider.Descriptor()
	manifest, ok := s.paymentManifestForProvider(descriptor.ID)
	if !ok {
		return nil, kernel.BadAuthRequest("支付插件清单不存在")
	}
	values, err := PlanProviderConfigUpdate(ConfigUpdateInput{
		Descriptor: descriptor,
		Manifest:   manifest,
		Current: func() (Config, error) {
			return LatestConfigValues(s.store, providerID, s.decryptPaymentConfig)
		},
		Request: ConfigUpdateRequest{
			Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes, Values: request.Values,
		},
		OrderCount:     func() (int64, error) { return s.store.PaymentOrderCountForProvider(providerID) },
		ValidateConfig: provider.ValidateConfig,
	})
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	ciphertext, err := s.deps.Encrypt(string(plain))
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(plain)
	config := &model.PaymentProviderConfig{
		ID: kernel.NewID(), ProviderID: descriptor.ID, PluginID: descriptor.PluginID, PluginVersion: descriptor.PluginVersion,
		Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes,
		ConfigCipher: ciphertext, ConfigDigest: hex.EncodeToString(digest[:]), CreatedBy: actor.ID,
	}
	if err := s.store.CreatePaymentProviderConfig(config); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "payment_provider.config.update", "payment_provider", providerID, "更新支付渠道配置", map[string]any{
		"version": config.Version, "enabled": config.Enabled, "closeAfterMinutes": config.CloseAfterMinutes,
	}); err != nil {
		return nil, err
	}
	items, err := s.AdminPaymentProviders(actor)
	if err != nil {
		return nil, err
	}
	for index := range items {
		if items[index].ID == providerID {
			return &items[index], nil
		}
	}
	return nil, errors.New("保存支付渠道配置后未找到渠道")
}

func (s *AppService) paymentProviderView(descriptor Descriptor) (PaymentProviderView, *model.PaymentProviderConfig, error) {
	view := PaymentProviderView{ID: descriptor.ID, PluginID: descriptor.PluginID, Name: descriptor.Name, Icon: descriptor.Icon, CheckoutMode: descriptor.CheckoutMode}
	if manifest, ok := s.paymentManifestForProvider(descriptor.ID); ok {
		if policy, found := ExpiryPolicy(manifest, descriptor.ID); found {
			view.CloseAfterMinutes = policy.DefaultMinutes
		}
	}
	available, err := s.deps.PluginState(descriptor.PluginID)
	if err == nil {
		view.PluginEnabled = available
		view.Enabled = available
	}
	config, configErr := s.store.LatestPaymentProviderConfig(descriptor.ID)
	if errors.Is(configErr, ErrNotFound) {
		return view, nil, nil
	}
	if configErr != nil {
		return view, nil, configErr
	}
	view.Configured = strings.TrimSpace(config.ConfigCipher) != ""
	view.Enabled = view.Enabled && config.Enabled
	view.CloseAfterMinutes = config.CloseAfterMinutes
	return view, config, nil
}

func (s *AppService) paymentManifestForProvider(providerID string) (protocol.Manifest, bool) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return protocol.Manifest{}, false
	}
	if raw, ok := s.deps.PluginManifest(providerID); ok {
		var manifest protocol.Manifest
		if json.Unmarshal(raw, &manifest) == nil {
			return manifest, true
		}
		return protocol.Manifest{}, false
	}
	return bundledPaymentManifestForProvider(providerID)
}

func bundledPaymentManifestForProvider(providerID string) (protocol.Manifest, bool) {
	for _, manifest := range BundledPluginManifests() {
		if _, ok := ProviderContribution(manifest, providerID); ok {
			return manifest, true
		}
	}
	return protocol.Manifest{}, false
}

func (s *AppService) decryptPaymentConfig(config *model.PaymentProviderConfig) (Config, error) {
	if config == nil {
		return nil, errors.New("支付渠道配置不存在")
	}
	plain, err := s.deps.Decrypt(config.ConfigCipher)
	if err != nil {
		return nil, err
	}
	values := make(Config)
	if err := json.Unmarshal([]byte(plain), &values); err != nil {
		return nil, errors.New("支付渠道配置内容无效")
	}
	return values, nil
}
