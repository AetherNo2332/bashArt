// 支付渠道配置：渠道列表、管理员配置保存（密钥加密存储）、清单与到期策略。
//
// 渠道实现全部来自已校验的支付插件包；没有可用插件时渠道列表为空，下单失败关闭，
// 绝不回退到宿主内置实现。渠道清单、配置校验与选项解析规则在 internal/payment。

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

func (s *Service) PaymentNotificationResponse(providerID string, success bool) (int, string, string) {
	return payment.NotificationResponseForWithRegistry(s.paymentRegistry, providerID, success, http.StatusInternalServerError)
}

func (s *Service) PaymentNotificationFailureResponse(providerID string, status int) (int, string, string) {
	return payment.NotificationResponseForWithRegistry(s.paymentRegistry, providerID, false, status)
}

func PaymentNotificationResponseFor(providerID string, success bool, failureStatus int) (int, string, string) {
	registry, _ := payment.NewRegistry()
	return payment.NotificationResponseForWithRegistry(registry, providerID, success, failureStatus)
}

func PaymentNotificationResponseForWithRegistry(registry *payment.Registry, providerID string, success bool, failureStatus int) (int, string, string) {
	return payment.NotificationResponseForWithRegistry(registry, providerID, success, failureStatus)
}

// PaymentProviders 不再要求积分功能：关闭积分后存储空间商品仍可在线购买。
// 每个渠道附带结算货币和已启用的支付方式，用户端据此展示按钮并预估跨币种实付金额。
func (s *Service) PaymentProviders(actor *model.User) ([]PaymentProviderView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	items := make([]PaymentProviderView, 0)
	for _, descriptor := range s.paymentRegistry.Descriptors() {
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

// paymentProviderOptions 解析渠道配置中宿主约定的两个字段：settlementCurrency（结算货币，缺省 CNY）
// 和清单 methodsField 指向的已启用支付方式列表。
func (s *Service) paymentProviderOptions(providerID string, values payment.Config) (payment.ProviderOptions, error) {
	manifest, ok := s.paymentManifestForProvider(providerID)
	return payment.ResolveProviderOptions(providerID, values, manifest, ok)
}

func paymentProviderMethods(contribution protocol.ManifestPaymentProvider, values payment.Config) ([]PaymentMethodView, error) {
	return payment.ProviderMethods(contribution, values)
}

func paymentSettlementCurrency(values payment.Config) (string, error) {
	return payment.SettlementCurrency(values)
}

func (s *Service) AdminPaymentProviders(actor *model.User) ([]AdminPaymentProviderView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	items := make([]AdminPaymentProviderView, 0)
	for _, descriptor := range s.paymentRegistry.Descriptors() {
		base, config, err := s.paymentProviderView(descriptor)
		if err != nil {
			return nil, err
		}
		manifest, _ := s.paymentManifestForProvider(descriptor.ID)
		view := AdminPaymentProviderView{PaymentProviderView: base, Values: map[string]string{}, SecretConfigured: map[string]bool{}, ConfigFields: manifest.Configuration.Fields}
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

func (s *Service) UpdatePaymentProviderConfig(actor *model.User, providerID string, request UpdatePaymentProviderConfigRequest) (*AdminPaymentProviderView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	provider, ok := s.paymentRegistry.Get(providerID)
	if !ok {
		return nil, BadAuthRequest("未知支付渠道")
	}
	descriptor := provider.Descriptor()
	manifest, ok := s.paymentManifestForProvider(descriptor.ID)
	if !ok {
		return nil, BadAuthRequest("支付插件清单不存在")
	}
	values, err := payment.PlanProviderConfigUpdate(payment.ConfigUpdateInput{
		Descriptor: descriptor,
		Manifest:   manifest,
		Current: func() (payment.Config, error) {
			return payment.LatestConfigValues(paymentProviderConfigStore{Repository: s.repo}, providerID, s.decryptPaymentConfig)
		},
		Request: payment.ConfigUpdateRequest{
			Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes, Values: request.Values,
		},
		OrderCount:     func() (int64, error) { return s.repo.PaymentOrderCountForProvider(providerID) },
		ValidateConfig: provider.ValidateConfig,
	})
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	ciphertext, err := s.encryptSettingSecret(string(plain))
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(plain)
	config := &model.PaymentProviderConfig{
		ID: newID(), ProviderID: descriptor.ID, PluginID: descriptor.PluginID, PluginVersion: descriptor.PluginVersion,
		Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes,
		ConfigCipher: ciphertext, ConfigDigest: hex.EncodeToString(digest[:]), CreatedBy: actor.ID,
	}
	if err := s.repo.CreatePaymentProviderConfig(config); err != nil {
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

func (s *Service) paymentProviderView(descriptor payment.Descriptor) (PaymentProviderView, *model.PaymentProviderConfig, error) {
	view := PaymentProviderView{ID: descriptor.ID, PluginID: descriptor.PluginID, Name: descriptor.Name, Icon: descriptor.Icon, CheckoutMode: descriptor.CheckoutMode}
	if manifest, ok := s.paymentManifestForProvider(descriptor.ID); ok {
		if policy, found := payment.ExpiryPolicy(manifest, descriptor.ID); found {
			view.CloseAfterMinutes = policy.DefaultMinutes
		}
	}
	state, err := s.pluginStateForUser(nil, descriptor.PluginID, s.Plugins())
	if err == nil {
		view.PluginEnabled = state.PlatformAvailable
		view.Enabled = state.PlatformAvailable
	}
	config, configErr := s.repo.LatestPaymentProviderConfig(descriptor.ID)
	if errors.Is(configErr, gorm.ErrRecordNotFound) {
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

func (s *Service) paymentManifestForProvider(providerID string) (protocol.Manifest, bool) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return protocol.Manifest{}, false
	}
	if s != nil {
		for _, plugin := range s.Plugins() {
			for _, contribution := range plugin.Manifest.Contributes.PaymentProviders {
				if contribution.ID == providerID {
					return protocolManifestFromPluginView(plugin), true
				}
			}
		}
	}
	return bundledPaymentManifestForProvider(providerID)
}

func bundledPaymentManifestForProvider(providerID string) (protocol.Manifest, bool) {
	for _, manifest := range payment.BundledPluginManifests() {
		if _, ok := payment.ProviderContribution(manifest, providerID); ok {
			return manifest, true
		}
	}
	return protocol.Manifest{}, false
}

func protocolManifestFromPluginView(plugin PluginView) protocol.Manifest {
	return protocol.Manifest{
		APIVersion: plugin.Manifest.APIVersion,
		Metadata: protocol.Metadata{
			ID: plugin.Manifest.ID, Version: plugin.Manifest.Version, Name: plugin.Manifest.Name,
			Vendor: plugin.Manifest.Author, Description: plugin.Manifest.Description,
			Documentation: plugin.Manifest.Documentation,
		},
		Surfaces:      plugin.Manifest.Surfaces,
		Runtime:       plugin.Manifest.Runtime,
		Permissions:   plugin.Manifest.Permissions,
		Configuration: plugin.Manifest.Configuration,
		Contributes:   plugin.Manifest.Contributes,
	}
}

func (s *Service) decryptPaymentConfig(config *model.PaymentProviderConfig) (payment.Config, error) {
	if config == nil {
		return nil, errors.New("支付渠道配置不存在")
	}
	plain, err := s.decryptSettingSecret(config.ConfigCipher)
	if err != nil {
		return nil, err
	}
	values := make(payment.Config)
	if err := json.Unmarshal([]byte(plain), &values); err != nil {
		return nil, errors.New("支付渠道配置内容无效")
	}
	return values, nil
}

func validatePaymentPublicBaseURL(value string) error {
	return payment.ValidatePublicBaseURL(value)
}

// paymentProviderConfigStore adapts the repository to the provider-config port.
type paymentProviderConfigStore struct {
	*repository.Repository
}
