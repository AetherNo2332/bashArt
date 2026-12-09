package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"time"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/audit"
	"yingce/backend/internal/channeladmin"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/generation"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
)

func EcommerceAgentNotFound(err error) bool        { return errors.Is(err, gorm.ErrRecordNotFound) }
func CreationPlatformFor(svc *Service) cp.Platform { return svc.CreationPlatform() }

func (s *Service) RequireExistingUserGroup(code string) (string, error) {
	return s.requireExistingUserGroup(code)
}

func (s *Service) NormalizeUserGroupCode(code string) string {
	return normalizeUserGroupCode(code)
}

type AppError = kernel.AppError
type AuthError = kernel.AppError
type ModelError = kernel.ModelError
type ModelErrorCode = kernel.ModelErrorCode

const (
	ErrCodeModelCapabilityNotSupported = kernel.ErrCodeModelCapabilityNotSupported
	ErrCodeModelPriceNotConfigured     = kernel.ErrCodeModelPriceNotConfigured
	ErrCodeModelRouteUnavailable       = kernel.ErrCodeModelRouteUnavailable
	ErrCodeProviderRequestFailed       = kernel.ErrCodeProviderRequestFailed
	ErrCodeModelCatalogMismatch        = kernel.ErrCodeModelCatalogMismatch
	ErrCodeInvalidModelSelection       = kernel.ErrCodeInvalidModelSelection
)

var (
	NewAppError                 = kernel.NewAppError
	WrapAppError                = kernel.WrapAppError
	RateLimited                 = kernel.RateLimited
	QuotaExceeded               = kernel.QuotaExceeded
	StorageCapacityExceeded     = kernel.StorageCapacityExceeded
	BadAuthRequest              = kernel.BadAuthRequest
	NotFound                    = kernel.NotFound
	Unauthorized                = kernel.Unauthorized
	Forbidden                   = kernel.Forbidden
	NewModelError               = kernel.NewModelError
	ModelCapabilityNotSupported = kernel.ModelCapabilityNotSupported
	ModelPriceNotConfigured     = kernel.ModelPriceNotConfigured
	ModelRouteUnavailable       = kernel.ModelRouteUnavailable
	ProviderRequestFailed       = kernel.ProviderRequestFailed
	ModelCatalogMismatch        = kernel.ModelCatalogMismatch
	InvalidModelSelection       = kernel.InvalidModelSelection
	IsModelError                = kernel.IsModelError
	GetModelErrorCode           = kernel.GetModelErrorCode
	FormatModelError            = kernel.FormatModelError
)

// 错误码和原因已迁到 kernel；此处保留兼容别名。
const (
	CodeOK                  = kernel.CodeOK
	CodeInvalidArgument     = kernel.CodeInvalidArgument
	CodeUnauthorized        = kernel.CodeUnauthorized
	CodeForbidden           = kernel.CodeForbidden
	CodeNotFound            = kernel.CodeNotFound
	CodeConflict            = kernel.CodeConflict
	CodeTooManyRequests     = kernel.CodeTooManyRequests
	CodeInternal            = kernel.CodeInternal
	CodeBadGateway          = kernel.CodeBadGateway
	CodeUnavailable         = kernel.CodeUnavailable
	CodeTimeout             = kernel.CodeTimeout
	CodeQuotaExceeded       = kernel.CodeQuotaExceeded
	CodeStorageReadOnly     = kernel.CodeStorageReadOnly
	CodeIdempotencyConflict = kernel.CodeIdempotencyConflict
	CodeRateLimited         = kernel.CodeRateLimited
)

type ErrorReason = kernel.ErrorReason

const (
	ReasonInvalidArgument              = kernel.ReasonInvalidArgument
	ReasonUnauthorized                 = kernel.ReasonUnauthorized
	ReasonForbidden                    = kernel.ReasonForbidden
	ReasonNotFound                     = kernel.ReasonNotFound
	ReasonConflict                     = kernel.ReasonConflict
	ReasonProjectNameConflict          = kernel.ReasonProjectNameConflict
	ReasonFailedPrecondition           = kernel.ReasonFailedPrecondition
	ReasonQuotaExceeded                = kernel.ReasonQuotaExceeded
	ReasonStorageCapacity              = kernel.ReasonStorageCapacityExceeded
	ReasonStorageReadOnly              = kernel.ReasonStorageReadOnly
	ReasonDramaBudget                  = kernel.ReasonDramaBudgetExhausted
	ReasonDramaSegmentChanged          = kernel.ReasonDramaSegmentChanged
	ReasonDramaEpisodeConfirmRequired  = kernel.ReasonDramaEpisodeConfirmRequired
	ReasonAgentInterjectionRunFinished = kernel.ReasonAgentInterjectionRunFinished
	ReasonAgentInterjectionDelivered   = kernel.ReasonAgentInterjectionDelivered
	ReasonAgentRunStateBusy            = kernel.ReasonAgentRunStateBusy
	ReasonRateLimited                  = kernel.ReasonRateLimited
	ReasonUnavailable                  = kernel.ReasonUnavailable
	ReasonTimeout                      = kernel.ReasonTimeout
	ReasonInternal                     = kernel.ReasonInternal
	ReasonBadGateway                   = kernel.ReasonBadGateway
	ReasonUpstreamDNSFailed            = kernel.ReasonUpstreamDNSFailed
)

var ReasonForStatus = kernel.ReasonForStatus

var publishSettingsKey = storage.PublishSettingsKey

// 原文摘自 app/admin_channels.go；由主线程迁入既有 app 宿主。
// 所需 import: internal/model、internal/platform；保留 workerRuntimeMu 和 s.platform 单例。

type platformHost struct {
	svc *Service
}

func (h platformHost) RequireAdmin(user *model.User) error {
	return h.svc.RequireAdmin(user)
}

func (h platformHost) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	return h.svc.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func (h platformHost) ChannelConcurrencyLimit(channelID string) (int, error) {
	channel, err := h.svc.repo.SystemChannel(channelID)
	if err != nil {
		return 0, err
	}
	return channel.ConcurrencyLimit, nil
}

// Platform shares policy caches and coordination with HTTP and background consumers.
func (s *Service) Platform() *platform.Service {
	if s == nil {
		return platform.New(nil, nil, nil)
	}
	s.workerRuntimeMu.Lock()
	defer s.workerRuntimeMu.Unlock()
	if s.platform == nil {
		s.platform = platform.New(s.repo, s.coordinator, platformHost{svc: s})
	}
	return s.platform
}

// Move these original host methods into existing app/service.go; do not move to systeminfo.

func (s *Service) ValidateRuntime() error {
	if s == nil {
		return nil
	}
	if s.pluginRuntimeErr != nil {
		return s.pluginRuntimeErr
	}
	return s.runtimeErr
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.closeCloudAgentMediaBatches()
	if s.agentWake != nil {
		s.agentWake.cancel()
		<-s.agentWake.done
	}
	if s.coordinator == nil || !s.coordinator.HasRedis() {
		return nil
	}
	return s.coordinator.Redis().Close()
}

// Merge into main-owned existing app host. Not a new app production file.
// Imports: encoding/json; internal/{ark,assets,kernel,model,storage};
// internal/policysettings/{secret,websearch}; internal/storage/settingsapp.
// Service aliases and anonymous fields (main):
// type SettingsSecrets = secret.Service; *SettingsSecrets
// type OSSSettings = settingsapp.Service; *OSSSettings
// type AgentSearchSettings = websearch.Service; *AgentSearchSettings
// Construct/inject BEFORE Ark/storage/channel/resource consumers.

type OSSSettingRequest = settingsapp.OSSSettingRequest
type PublicOSSSetting = settingsapp.PublicOSSSetting
type AgentWebSearchSettingRequest = websearch.AgentWebSearchSettingRequest
type PublicAgentWebSearchSetting = websearch.PublicAgentWebSearchSetting
type agentWebSearchSettingValue = websearch.SettingValue
type ArkPrivateAssetSettingRequest = ark.SettingRequest
type PublicArkPrivateAssetSetting = ark.PublicSetting

// Compatibility constants; prefer test-only aliases when only tests consume.
const ossSettingKey = "oss"
const agentWebSearchSettingKey = "agent_web_search"
const encryptedSettingPrefix = secret.EncryptedSettingPrefix
const defaultOSSPathPrefix = "open-ai-canvas"
const aliyunOSSProvider = "aliyun"
const tencentCOSProvider = "tencent"
const qiniuKodoProvider = "qiniu"
const volcengineTOSProvider = "volcengine"
const s3Provider = "s3"
const unsupportedOSSProviderMessage = "仅支持阿里云 OSS、腾讯云 COS、七牛云 Kodo、火山引擎 TOS 和通用 S3"

var ossSettingFromRequest = settingsapp.SettingFromRequest
var defaultOSSSetting = settingsapp.DefaultSetting
var supportedOSSProvider = settingsapp.SupportedProvider
var archiveOSSProviderCredentials = settingsapp.ArchiveProviderCredentials

// Key acquisition keeps the original dataDir, including literal Service fixtures.
// A local lightweight owner is safe: key bytes stay authoritative on disk and
// creation still uses the original exclusive publication; no cached second key.
func (s *Service) settingsSecretOwner() (*secret.Service, error) {
	if s == nil {
		return nil, secret.ErrUnavailable
	}
	if s.SettingsSecrets != nil {
		return s.SettingsSecrets, nil
	}
	return secret.New(s.dataDir)
}
func (s *Service) settingsEncryptionKey() ([]byte, error) {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return nil, e
	}
	return v.Key()
}
func (s *Service) ResourceSigningKey() ([]byte, error) { return s.settingsEncryptionKey() }
func (s *Service) encryptSettingSecret(value string) (string, error) {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return "", e
	}
	return v.EncryptSettingSecret(value)
}
func (s *Service) decryptSettingSecret(value string) (string, error) {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return "", e
	}
	return v.DecryptSettingSecret(value)
}

// Explicit public wrappers avoid nil promoted receiver dereference and reuse owner.
func (s *Service) EncryptSettingSecret(value string) (string, error) {
	return s.encryptSettingSecret(value)
}
func (s *Service) DecryptSettingSecret(value string) (string, error) {
	return s.decryptSettingSecret(value)
}
func (s *Service) protectTaskSecrets(value any) error {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return e
	}
	return v.ProtectTaskSecrets(value)
}
func (s *Service) decryptTaskSecrets(value any) error {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return e
	}
	return v.DecryptTaskSecrets(value)
}
func (s *Service) decryptTaskInputJSON(raw string) (string, error) {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return "", e
	}
	return v.DecryptTaskInputJSON(raw)
}
func (s *Service) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	v, e := s.settingsSecretOwner()
	if e != nil {
		return nil, e
	}
	return v.ProtectTaskSecretsRaw(raw)
}
func (s *Service) sealTaskMedia(task *model.Task, descriptor assets.MediaDescriptor, plan assets.DirectPlan) (assets.MediaDescriptor, error) {
	if task == nil {
		return assets.MediaDescriptor{}, kernel.BadAuthRequest("任务不可用")
	}
	key, err := s.settingsEncryptionKey()
	if err != nil {
		return assets.MediaDescriptor{}, err
	}
	return assets.SealTaskMedia(key, task.UserID, task.ID, descriptor, plan)
}
func (s *Service) readOSSSetting() (*model.SystemSetting, storage.Settings, error) {
	if s == nil {
		return nil, storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.LoadPlatformSetting()
}
func (s *Service) readUserOSSSetting(id string) (*model.UserOSSSetting, storage.Settings, error) {
	if s == nil {
		return nil, storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.LoadUserSetting(id)
}
func (s *Service) readUserOSSSettingByID(user, id string) (*model.UserOSSSetting, storage.Settings, error) {
	if s == nil {
		return nil, storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.LoadUserSettingByID(user, id)
}
func (s *Service) userOSSSettingValue(row *model.UserOSSSetting) (storage.Settings, error) {
	if s == nil {
		return storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.UserSettingValue(row)
}
func (s *Service) encryptOSSSettingSecrets(v storage.Settings) (storage.Settings, error) {
	if s == nil {
		return storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.EncryptStorageSetting(v)
}
func (s *Service) decryptOSSSettingSecrets(v *storage.Settings) (bool, error) {
	if s == nil {
		return false, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.DecryptStorageSetting(v)
}
func (s *Service) readAgentWebSearchSetting() (*model.SystemSetting, websearch.SettingValue, error) {
	if s == nil {
		return nil, websearch.SettingValue{}, websearch.ErrUnavailable
	}
	return s.AgentSearchSettings.ReadSetting()
}
func (s *Service) agentWebSearchEnabled() (bool, error) {
	if s == nil {
		return false, websearch.ErrUnavailable
	}
	return s.AgentSearchSettings.Enabled()
}
func (s *Service) AdminArkPrivateAssetSetting(actor *model.User) (*ark.PublicSetting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.ErrUnavailable
	}
	if e := s.ArkRuntime.Ready(); e != nil {
		return nil, e
	}
	return s.ArkRuntime.AdminSetting(actor)
}
func (s *Service) UpdateArkPrivateAssetSetting(actor *model.User, req ark.SettingRequest) (*ark.PublicSetting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.ErrUnavailable
	}
	if e := s.ArkRuntime.Ready(); e != nil {
		return nil, e
	}
	return s.ArkRuntime.UpdateSetting(actor, req)
}
func (s *Service) readArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.Setting{}, ark.ErrUnavailable
	}
	if e := s.ArkRuntime.Ready(); e != nil {
		return nil, ark.Setting{}, e
	}
	return s.ArkRuntime.LoadSetting()
}

func (s *Service) RequireAdmin(actor *model.User) error { return channeladmin.RequireAdmin(actor) }

func (s *Service) appendAdminAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	event, err := channeladmin.NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}
func newAdminAuditEvent(actor *model.User, action, targetType, targetID, summary string, metadata any) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
}
func (s *Service) appendAuditEvent(event audit.Event) error {
	return audit.WithAudit(context.Background(), s.repo, event)
}

func (s *Service) AgentSkillDefaultsLocker() sync.Locker {
	if s == nil {
		return nil
	}
	return &s.agentSkillDefaultsMu
}
func (s *Service) ConfigureUpdateManager(manager updateadmin.UpdateManager) {
	s.updateManager = manager
	if s.AdminUpdates != nil {
		s.AdminUpdates.ConfigureUpdateManager(manager)
	}
}
func (s *Service) ConfiguredUpdateManager() updateadmin.UpdateManager {
	if s == nil {
		return nil
	}
	return s.updateManager
}
func (s *Service) ClearAdminMemoryCaches() int {
	s.initReadCaches()
	count := s.concurrencyReadCache.ClearAndCount() + s.textReplayReadCache.ClearAndCount()
	if s.ModelRuntime != nil {
		count += s.ModelRuntime.ClearModelCaches()
	}
	return count
}

func (s *Service) PlatformCoordinator() *platform.Coordinator {
	if s == nil {
		return nil
	}
	return s.coordinator
}

func (s *Service) DecryptTaskInputJSON(raw string) (string, error) {
	return s.decryptTaskInputJSON(raw)
}
func (s *Service) NewAdminAuditRaw(actor *model.User, action, kind, id, summary string, raw json.RawMessage) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, raw)
}
func (s *Service) AppendAdminAuditRaw(actor *model.User, action, kind, id, summary string, raw json.RawMessage) error {
	return s.appendAdminAudit(actor, action, kind, id, summary, raw)
}

// Model access captures one group snapshot for both visibility and pricing.
func (s *Service) modelAccess(access *userGroupAccess) *logicalmodel.Access {
	if access == nil {
		return nil
	}
	return &logicalmodel.Access{UserID: access.userID, AllowsChannel: access.allowsChannel, Pricing: access.pricing,
		ResolveSelection: func(raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
			var input map[string]any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&input); err != nil {
				return nil, err
			}
			var extra any
			if err := decoder.Decode(&extra); err != io.EOF {
				return nil, BadAuthRequest("任务输入格式无效")
			}
			input, err := s.resolveSystemChannelModelSelection(access, input, kind, operation)
			next, encodeErr := json.Marshal(input)
			if encodeErr != nil {
				return nil, encodeErr
			}
			return next, err
		}}
}
func (s *Service) ModelUserAccess(userID string) (*logicalmodel.Access, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	return s.modelAccess(access), nil
}
func (s *Service) ModelSystemAccess() (*logicalmodel.Access, error) {
	access, err := s.systemGroupAccess()
	if err != nil {
		return nil, err
	}
	return s.modelAccess(access), nil
}

// Capability normalization composes the shared generation policy with host registry/package I/O.
func NormalizeModelCapabilityConfig(capability, protocolID string, input *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
	return NormalizeModelCapabilityConfigForModel(capability, protocolID, "", input)
}
func NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var registry *protocol.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return generation.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, generation.CapabilityNormalization{
		Registry: registry, NormalizeThinking: func(value *generation.TextThinkingConfig, id string, max int) (*generation.TextThinkingConfig, error) {
			return normalizeTextThinkingConfig(value, thinkingWireForProtocol(id, registry), max)
		}, NormalizeScreenSpec: normalizeAutoDLVideoScreenSpec,
	})
}
func normalizeAutoDLVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	dir, err := plugincenter.OfficialPluginPackageDir()
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	pkg, err := plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	return generation.NormalizeAutoDLVideoScreenSpec(profile, modelName, pkg.Info.Manifest.Contributes.Workflows)
}
func normalizedChannelModelCapability(item *model.ChannelModel, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var record *providercatalog.CapabilityRecord
	if item != nil {
		record = &providercatalog.CapabilityRecord{Capability: item.Capability, ConfigJSON: item.CapabilityConfigJSON, Protocol: string(item.Protocol), ProviderModelKey: item.ProviderModelKey, ModelKey: item.ModelKey}
	}
	return providercatalog.NormalizedChannelModelCapability(record, NormalizeModelCapabilityConfigForModel, registries...)
}

// ValidateChannelOutboundURL keeps all provider channels on the server-side
// outbound policy. Local desktop endpoints are intentionally unsupported.
func (s *Service) ValidateChannelOutboundURL(rawURL string) (*url.URL, error) {
	return ValidateOutboundURL(rawURL)
}

// OutboundHTTPClientForChannel 返回渠道专用的出站 HTTP 客户端。
// proxyURL 非空时使用渠道级代理（socks5/socks5h/http/https），否则回退到全局客户端。
func (s *Service) OutboundHTTPClientForChannel(timeout time.Duration, _ *url.URL, proxyURL string) *http.Client {
	return OutboundHTTPClientWithProxy(timeout, proxyURL)
}

type OutboundHeader = outbound.OutboundHeader

const (
	CustomRelayHeadersHeader = outbound.CustomRelayHeadersHeader
	DefaultOutboundUserAgent = outbound.DefaultOutboundUserAgent
)

var (
	ValidateOutboundURL         = outbound.ValidateOutboundURLForAPI
	ValidateCustomRelayURL      = outbound.ValidateCustomRelayURLForAPI
	ValidateProxyURL            = outbound.ValidateProxyURLForAPI
	OutboundHTTPClient          = outbound.OutboundHTTPClient
	OutboundHTTPClientWithProxy = outbound.OutboundHTTPClientWithProxy
	ApplyDefaultOutboundHeaders = outbound.ApplyDefaultOutboundHeaders
	NormalizeOutboundHeaders    = outbound.NormalizeOutboundHeadersForAPI
	ApplyOutboundHeaders        = outbound.ApplyOutboundHeaders
	EncodeOutboundHeadersJSON   = outbound.EncodeOutboundHeadersJSONForAPI
	ParseOutboundHeadersJSON    = outbound.ParseOutboundHeadersJSONForAPI
	DecodeRelayOutboundHeaders  = outbound.DecodeRelayOutboundHeadersForAPI
	CustomRelayHTTPClient       = outbound.CustomRelayHTTPClient
	ValidateOutboundHost        = outbound.ValidateOutboundHostForAPI
	AllowedPrivateUpstreamHost  = outbound.AllowedPrivateUpstreamHost
)

type ModelRequestIntent = logicalmodel.Intent
type RoutedModel = logicalmodel.RoutedModel
type CapabilitySpec = generation.CapabilitySpec
type LogicalModelQuote = logicalmodel.LogicalModelQuote
type QuoteReferenceVideo = logicalmodel.QuoteReferenceVideo
type ChannelModelQuoteRequest = logicalmodel.ChannelModelQuoteRequest
type ModelCatalogResponse = providercatalog.ModelCatalogResponse
type PublicLogicalModel = logicalmodel.PublicLogicalModel

func (s *Service) prepareChannelModelQuote(userID string, req logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.PreparedChannelModelQuote, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	return s.ModelRuntime.PrepareChannelModelQuote(userID, req)
}

func (s *Service) SaveAdminLogicalModel(actor *model.User, id string, req logicalmodel.LogicalModelRequest) (*logicalmodel.AdminLogicalModel, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, e := json.Marshal(req)
	if e != nil {
		return nil, e
	}
	raw, e = s.ModelRuntime.SaveAdminLogicalModelStateRaw(actor, id, raw, req.SourceChannelModelID)
	if e != nil {
		return nil, e
	}
	var v logicalmodel.AdminLogicalModel
	e = decodeModelHostJSON(raw, &v)
	return &v, e
}
func (s *Service) NormalizedChannelModelCapabilityRaw(raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	return s.ModelRuntime.NormalizedChannelModelCapabilityRaw(raw)
}
