package payment

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// Bundled plugin and provider ids of the host-shipped payment adapters. The
// executables still come from validated plugin packages; these manifests only
// describe the host contract used for configuration and expiry policy.
const (
	PluginWeChatNative = "official-payment-wechat-native"
	PluginAlipayPage   = "official-payment-alipay-page"
	PluginXunHuPay     = "official-payment-xunhupay"
	PluginZhiFuFM      = "official-payment-zhifufm"
	PluginEpay         = "official-payment-epay"
	ProviderWeChat     = "wechat-native"
	ProviderAlipay     = "alipay-page-pay"
	ProviderXunHuPay   = "xunhupay-aggregate"
	ProviderZhiFuFM    = "zhifufm-pay"
	ProviderEpay       = "epay"
)

// Method is a selectable payment method inside a provider.
type Method struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

// ProviderOptions is the host-normalized provider configuration surface:
// settlement currency plus the enabled payment methods.
type ProviderOptions struct {
	SettlementCurrency string
	Methods            []Method
}

// ConfigUpdateRequest is the admin provider configuration document.
type ConfigUpdateRequest struct {
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"closeAfterMinutes"`
	Values            map[string]string `json:"values"`
}

// ConfigUpdateInput gathers the facts needed to validate a provider
// configuration version before it is encrypted and persisted. Current loads
// the decrypted values of the latest version; it is called only after the
// expiry policy checks so an invalid request never touches storage.
type ConfigUpdateInput struct {
	Descriptor     Descriptor
	Manifest       protocol.Manifest
	Current        func() (Config, error)
	Request        ConfigUpdateRequest
	OrderCount     func() (int64, error)
	ValidateConfig func(Config) error
}

// BundledPluginManifests returns the host-shipped payment manifests. They are
// always disabled by default and require an installed, validated package.
func BundledPluginManifests() []protocol.Manifest {
	return []protocol.Manifest{
		pluginManifest(
			PluginWeChatNative,
			ProviderWeChat,
			"微信支付 Native",
			"微信支付",
			"微信支付 Native 扫码充值适配器。",
			"host:wechatpay-v3-native",
			"brand:wechat-pay",
			"qr_code",
			wechatConfiguration(),
		),
		pluginManifest(
			PluginAlipayPage,
			ProviderAlipay,
			"支付宝电脑网站支付",
			"支付宝",
			"支付宝 alipay.trade.page.pay 电脑网站充值适配器。",
			"host:alipay-page-pay",
			"brand:alipay",
			"redirect",
			alipayConfiguration(),
		),
	}
}

func pluginManifest(pluginID, providerID, name, vendor, description, runtime, icon, checkoutMode string, configuration protocol.ManifestConfiguration) protocol.Manifest {
	return protocol.Manifest{
		APIVersion: "yingce.plugin/v1",
		Metadata: protocol.Metadata{
			ID: pluginID, Version: "1.0.0", Name: name, Vendor: vendor,
			Description: description, Enabled: false, Installable: true,
			Documentation: "# " + name + "\n\n系统宿主支付适配器。后端负责密钥、验签、查单、关单和对账。",
		},
		Surfaces:      []string{"wallet", "settings"},
		Runtime:       protocol.ManifestRuntime{Backend: runtime, Web: "host"},
		Permissions:   []string{"payment.create", "payment.query", "payment.close", "payment.reconcile"},
		Configuration: configuration,
		Contributes: protocol.ManifestContributions{PaymentProviders: []protocol.ManifestPaymentProvider{{
			ID: providerID, Label: name, Icon: icon, CheckoutMode: checkoutMode,
			IdentityFields:      identityFields(providerID),
			NotificationSuccess: notificationSuccess(providerID), NotificationFailure: notificationFailure(providerID),
			ExpiryPolicy: protocol.ManifestPaymentExpiryPolicy{DefaultMinutes: 30, MinMinutes: 5, MaxMinutes: 1440},
		}}},
	}
}

func identityFields(providerID string) []string {
	switch providerID {
	case ProviderWeChat:
		return []string{"appId", "mchId"}
	case ProviderAlipay:
		return []string{"appId", "sellerId"}
	default:
		return nil
	}
}

func notificationSuccess(providerID string) protocol.ManifestPaymentResponse {
	if providerID == ProviderAlipay {
		return protocol.ManifestPaymentResponse{Status: 200, ContentType: "text/plain; charset=utf-8", Body: "success"}
	}
	return protocol.ManifestPaymentResponse{Status: 204}
}

func notificationFailure(providerID string) protocol.ManifestPaymentResponse {
	if providerID == ProviderAlipay {
		return protocol.ManifestPaymentResponse{Status: 400, ContentType: "text/plain; charset=utf-8", Body: "failure"}
	}
	return protocol.ManifestPaymentResponse{Status: 400}
}

func wechatConfiguration() protocol.ManifestConfiguration {
	return protocol.ManifestConfiguration{Fields: []protocol.ManifestField{
		{Name: "publicBaseUrl", Type: "url", Label: "服务器公网地址", Required: true, Description: "用于生成微信支付回调地址，必须可被微信访问。"},
		{Name: "appId", Type: "string", Label: "AppID", Required: true},
		{Name: "mchId", Type: "string", Label: "商户号", Required: true},
		{Name: "merchantSerialNo", Type: "string", Label: "商户证书序列号", Required: true},
		{Name: "merchantPrivateKey", Type: "textarea", Label: "商户 API 私钥", Required: true, Secret: true},
		{Name: "apiV3Key", Type: "password", Label: "APIv3 密钥", Required: true, Secret: true},
		{Name: "wechatPayPublicKeyId", Type: "string", Label: "微信支付公钥 ID", Required: true},
		{Name: "wechatPayPublicKey", Type: "textarea", Label: "微信支付公钥", Required: true, Secret: true},
	}}
}

func alipayConfiguration() protocol.ManifestConfiguration {
	return protocol.ManifestConfiguration{Fields: []protocol.ManifestField{
		{Name: "publicBaseUrl", Type: "url", Label: "服务器公网地址", Required: true, Description: "用于生成支付宝异步通知和同步返回地址。"},
		{Name: "appId", Type: "string", Label: "应用 AppID", Required: true},
		{Name: "sellerId", Type: "string", Label: "支付宝商户 PID", Required: true},
		{Name: "merchantPrivateKey", Type: "textarea", Label: "应用私钥", Required: true, Secret: true},
		{Name: "alipayPublicKey", Type: "textarea", Label: "支付宝公钥", Required: true, Secret: true},
		{Name: "gateway", Type: "url", Label: "支付宝网关", Required: true, Default: "https://openapi.alipay.com/gateway.do"},
	}}
}

// NotificationResponseForWithRegistry maps the provider descriptor's declared
// acknowledgement onto an HTTP response. An empty content type keeps the plain
// text default; a zero status falls back to the caller's failure status.
func NotificationResponseForWithRegistry(registry *Registry, providerID string, success bool, failureStatus int) (int, string, string) {
	if registry != nil {
		if provider, ok := registry.Get(providerID); ok {
			descriptor := provider.Descriptor()
			response := descriptor.NotificationFailure
			if success {
				response = descriptor.NotificationSuccess
			}
			status := response.Status
			if status == 0 {
				status = failureStatus
			}
			contentType, body := response.ContentType, response.Body
			if contentType == "" {
				contentType = "text/plain; charset=utf-8"
			}
			return status, contentType, body
		}
	}
	if success {
		return http.StatusNoContent, "", ""
	}
	return failureStatus, "", ""
}

// ProviderContribution finds the manifest contribution for a provider id.
func ProviderContribution(manifest protocol.Manifest, providerID string) (protocol.ManifestPaymentProvider, bool) {
	for _, contribution := range manifest.Contributes.PaymentProviders {
		if contribution.ID == providerID {
			return contribution, true
		}
	}
	return protocol.ManifestPaymentProvider{}, false
}

// ResolveProviderOptions parses the host-defined settlementCurrency field and
// the manifest methods field of a provider configuration.
func ResolveProviderOptions(providerID string, values Config, manifest protocol.Manifest, hasManifest bool) (ProviderOptions, error) {
	currency, err := SettlementCurrency(values)
	if err != nil {
		return ProviderOptions{}, err
	}
	options := ProviderOptions{SettlementCurrency: currency}
	if !hasManifest {
		return options, nil
	}
	contribution, ok := ProviderContribution(manifest, providerID)
	if !ok {
		return options, nil
	}
	options.Methods, err = ProviderMethods(contribution, values)
	return options, err
}

// ProviderMethods derives the enabled payment methods from the manifest
// catalog and the comma/newline separated configuration value. Entries outside
// the catalog keep the configured name. An empty value returns an empty list so
// the plugin can fall back to its own default method.
func ProviderMethods(contribution protocol.ManifestPaymentProvider, values Config) ([]Method, error) {
	catalog := make(map[string]protocol.ManifestPaymentMethod, len(contribution.Methods))
	for _, method := range contribution.Methods {
		catalog[method.ID] = method
	}
	field := strings.TrimSpace(contribution.MethodsField)
	if field == "" {
		methods := make([]Method, 0, len(contribution.Methods))
		for _, method := range contribution.Methods {
			methods = append(methods, Method{ID: method.ID, Name: method.Label, Icon: method.Icon})
		}
		return methods, nil
	}
	raw := strings.NewReplacer("\n", ",", "\r", ",", "，", ",").Replace(values[field])
	methods := make([]Method, 0)
	seen := make(map[string]struct{})
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, label, _ := strings.Cut(entry, ":")
		id, label = strings.ToLower(strings.TrimSpace(id)), strings.TrimSpace(label)
		if !protocol.ValidPaymentMethodID(id) {
			return nil, kernel.BadAuthRequest("支付方式 " + entry + " 无效：ID 只能包含小写字母、数字、- 或 _，最长 32 位")
		}
		if len([]rune(label)) > 40 {
			return nil, kernel.BadAuthRequest("支付方式 " + id + " 的名称不能超过 40 个字符")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		method := Method{ID: id, Name: label}
		if known, ok := catalog[id]; ok {
			method.Name = kernel.FirstNonEmpty(label, known.Label)
			method.Icon = known.Icon
		}
		method.Name = kernel.FirstNonEmpty(method.Name, id)
		methods = append(methods, method)
	}
	if len(methods) > 20 {
		return nil, kernel.BadAuthRequest("同一渠道最多启用 20 种支付方式")
	}
	return methods, nil
}

// ExpiryPolicy resolves the unpaid-order expiry policy declared by a manifest.
// A single-contribution manifest applies to that provider even if the id
// changed during an upgrade.
func ExpiryPolicy(manifest protocol.Manifest, providerID string) (protocol.ManifestPaymentExpiryPolicy, bool) {
	for _, contribution := range manifest.Contributes.PaymentProviders {
		if contribution.ID == providerID {
			return contribution.ExpiryPolicy, true
		}
	}
	if len(manifest.Contributes.PaymentProviders) == 1 {
		return manifest.Contributes.PaymentProviders[0].ExpiryPolicy, true
	}
	return protocol.ManifestPaymentExpiryPolicy{}, false
}

// MergeProviderValues applies the submitted configuration onto the current
// values. Secret fields only change when a non-empty replacement is supplied;
// declared defaults only fill empty fields that were not submitted.
func MergeProviderValues(values Config, manifest protocol.Manifest, requested map[string]string) {
	for _, field := range manifest.Configuration.Fields {
		value, supplied := requested[field.Name]
		value = strings.TrimSpace(value)
		if field.Secret && (!supplied || value == "") {
			continue
		}
		if !supplied && field.Default != nil && strings.TrimSpace(values[field.Name]) == "" {
			value = strings.TrimSpace(fmt.Sprint(field.Default))
		}
		values[field.Name] = value
	}
}

// ChangedIdentityField reports the first identity field whose non-empty
// previous value changed. Merchant identity changes are rejected once orders
// exist because the historical orders can no longer be verified.
func ChangedIdentityField(identityFields []string, previous map[string]string, values Config) string {
	for _, field := range identityFields {
		if previous[field] != "" && strings.TrimSpace(values[field]) != previous[field] {
			return field
		}
	}
	return ""
}

// ValidatePublicBaseURL accepts only an HTTP(S) root address without user
// info, fragment, query or path.
func ValidatePublicBaseURL(value string) error {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(value), "/"))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || (parsed.Path != "" && parsed.Path != "/") {
		return errors.New("服务器公网地址必须是有效的 HTTP(S) 根地址")
	}
	return nil
}

// PlanProviderConfigUpdate validates a provider configuration version and
// returns the values to encrypt. It performs no persistence.
func PlanProviderConfigUpdate(input ConfigUpdateInput) (Config, error) {
	policy, ok := ExpiryPolicy(input.Manifest, input.Descriptor.ID)
	if !ok {
		return nil, validation(ErrProviderConfigMissing, kernel.BadAuthRequest("支付插件清单不存在"))
	}
	if err := ValidateCloseAfterMinutes(policy, input.Request.CloseAfterMinutes); err != nil {
		return nil, err
	}
	if input.Current == nil {
		return nil, errors.New("payment config loader is required")
	}
	current, err := input.Current()
	if err != nil {
		return nil, err
	}
	values := make(Config, len(current)+len(input.Request.Values))
	for key, value := range current {
		values[key] = value
	}
	previousIdentity := make(map[string]string, len(input.Descriptor.IdentityFields))
	for _, field := range input.Descriptor.IdentityFields {
		previousIdentity[field] = strings.TrimSpace(current[field])
	}
	MergeProviderValues(values, input.Manifest, input.Request.Values)
	if changed := ChangedIdentityField(input.Descriptor.IdentityFields, previousIdentity, values); changed != "" {
		if input.OrderCount == nil {
			return nil, kernel.BadAuthRequest("该渠道已有历史订单，首期不支持切换商户身份；请保持 " + changed + " 不变")
		}
		orderCount, err := input.OrderCount()
		if err != nil {
			return nil, err
		}
		if orderCount > 0 {
			return nil, kernel.BadAuthRequest("该渠道已有历史订单，首期不支持切换商户身份；请保持 " + changed + " 不变")
		}
	}
	if base := values["publicBaseUrl"]; base != "" {
		if err := ValidatePublicBaseURL(base); err != nil {
			return nil, kernel.BadAuthRequest(err.Error())
		}
	}
	if _, err := ResolveProviderOptions(input.Descriptor.ID, values, input.Manifest, true); err != nil {
		return nil, err
	}
	if input.Request.Enabled {
		if strings.TrimSpace(values["publicBaseUrl"]) == "" {
			return nil, kernel.BadAuthRequest("启用支付渠道前必须填写服务器公网地址")
		}
		if input.ValidateConfig != nil {
			if err := input.ValidateConfig(values); err != nil {
				return nil, kernel.BadAuthRequest(err.Error())
			}
		}
	}
	return values, nil
}

// ValidateCloseAfterMinutes enforces the manifest expiry policy.
func ValidateCloseAfterMinutes(policy protocol.ManifestPaymentExpiryPolicy, minutes int) error {
	if minutes < policy.MinMinutes || minutes > policy.MaxMinutes {
		return kernel.BadAuthRequest(fmt.Sprintf("未支付关闭时间必须为 %d-%d 分钟", policy.MinMinutes, policy.MaxMinutes))
	}
	return nil
}

// LatestConfigValues loads and decrypts the current provider configuration.
// A missing row returns an empty config so callers can build the first version.
func LatestConfigValues(store ProviderConfigStore, providerID string, decrypt func(*model.PaymentProviderConfig) (Config, error)) (Config, error) {
	current, err := store.LatestPaymentProviderConfig(providerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	return decrypt(current)
}
