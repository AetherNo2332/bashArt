package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"sync"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/audit"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/channeladmin"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
	tasks "yingce/backend/internal/task/canvasbinding"
)

func EcommerceAgentNotFound(err error) bool        { return errors.Is(err, gorm.ErrRecordNotFound) }
func CreationPlatformFor(svc *Service) cp.Platform { return svc.CreationPlatform() }

func (s *Service) BillingFailureRequiresReview(orderID, taskID string, err error) bool {
	if s == nil {
		return true
	}
	return s.taskBilling().BillingFailureRequiresReview(orderID, taskID, err)
}

func (s *Service) WakeTaskDispatcher() { s.wakeTaskDispatcher() }

func (s *Service) Projects() *projectmod.Service { return s.ProjectLegacy }
func (s *Service) ProjectDecryptTaskInputJSON(raw string) (string, error) {
	return s.decryptTaskInputJSON(raw)
}
func (s *Service) ProjectEnsureDramaCanvasBudget(projectID string) error {
	if s == nil || s.DramaApplication == nil {
		return errors.New("drama runtime unavailable")
	}
	return s.DramaApplication.CheckCanvasBudget(projectID)
}
func (s *Service) ProjectCharacterTaskLocker() sync.Locker { return &s.characterTaskMu }
func (s *Service) ProjectLog(userID, taskID, level, message, detail string) error {
	return s.log(userID, taskID, level, message, detail)
}

func (s *Service) SettingsEncryptionKey() ([]byte, error) {
	if s == nil || s.SettingsSecrets == nil {
		return nil, secret.ErrUnavailable
	}
	return s.settingsEncryptionKey()
}

func (s *Service) TaskBillingRuntime() *taskBillingCoordinator {
	return s.taskBilling()
}

// PrepareCreationTask retains host-only admission and control authority while
// sharing the ordinary task preflight, selected records and billing order.
func (s *Service) PrepareCreationTask(userID string, request cpapp.TaskRequest, admission *cpapp.Admission, canvasID string) (cpapp.PreparedTask, error) {
	if s == nil || s.ModelRuntime == nil || s.VideoProcessingRuntime == nil {
		return cpapp.PreparedTask{}, errors.New("task preparation runtime unavailable")
	}
	var input map[string]any
	if err := logicalmodel.DecodeStateJSON(request.Input, &input); err != nil {
		return cpapp.PreparedTask{}, err
	}
	prepared := &creationTaskPreparation{}
	req := CreateTaskRequest{
		ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation,
		Prompt: request.Prompt, Provider: request.Provider, Model: request.Model,
		LogicalModelID: request.LogicalModelID, RouteKind: request.RouteKind,
		IdempotencyKey: request.IdempotencyKey, ClientOperationID: request.ClientOperationID,
		Input: input, TraceID: request.TraceID, RequestID: request.RequestID,
		workbenchKind: request.WorkbenchKind, creationPrepare: prepared,
	}
	if admission != nil {
		req.admission = &taskAdmission{ID: admission.ID, MaxCharge: admission.MaxCharge,
			AgentRunID: admission.AgentRunID, GenerationID: admission.GenerationID,
			ApprovalID: admission.ApprovalID, Status: admission.Status, Stage: admission.Stage}
	}
	if canvasID != "" {
		req.control = canvasTaskControl(canvasID)
	}
	task, err := s.CreateTask(userID, req)
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	return cpapp.PreparedTask{Task: task, Order: prepared.Order, Routed: prepared.Routed,
		PinnedRoute: prepared.PinnedRoute, ChannelID: prepared.ChannelID,
		ChannelModelID: prepared.ChannelModelID, ChannelModel: prepared.ChannelModel,
		ChannelUpdatedAt: prepared.ChannelUpdatedAt, ModelUpdatedAt: prepared.ModelUpdatedAt}, nil
}

// CommitCreationPlatformTask receives input already protected by generation.
// The original quota transaction owns task/order/submission/control writes and
// wakes the dispatcher only after a successful commit.
func (s *Service) CommitCreationPlatformTask(task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission, dramaJob *model.DramaJob) error {
	if s == nil || s.repo == nil || task == nil {
		return cpapp.ErrApplicationUnavailable
	}
	if dramaJob != nil {
		if s.DramaApplication == nil {
			return cpapp.ErrApplicationUnavailable
		}
		_, err := s.DramaApplication.PersistJobTask(dramaJob, task, order, record)
		return err
	}
	if s.AnalyticsApplication == nil {
		return cpapp.ErrApplicationUnavailable
	}
	controlHook, err := s.EcommercePlatformTaskHook(task)
	if err != nil {
		return err
	}
	if order != nil {
		task.BillingOrderID = order.ID
	}
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	if err := s.createTaskWithinStorageQuota(task, order, policy, controlHook, record); err != nil {
		return err
	}
	s.AnalyticsApplication.RecordActivity(task.UserID, "task", 1)
	if task.Status == model.TaskStatusTextReplay {
		_ = s.log(task.UserID, task.ID, "info", "文本持久化任务已创建（前端自管）", "")
	} else {
		_ = s.log(task.UserID, task.ID, "info", "任务已进入队列", "")
	}
	return nil
}

// CreationModelCatalog projects the existing group-filtered model catalogs;
// visibility, pricing and capability matching remain owned by ModelRuntime.
func (s *Service) CreationModelCatalog(userID string, capability cp.Capability) (cp.ModelCatalog, error) {
	if s == nil || s.ModelRuntime == nil {
		return cp.ModelCatalog{}, cpapp.ErrApplicationUnavailable
	}
	access, err := s.ModelUserAccess(userID)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	intent, err := json.Marshal(&logicalmodel.Intent{Capability: string(capability)})
	if err != nil {
		return cp.ModelCatalog{}, err
	}
	raw, err := s.ModelRuntime.PublicSystemChannelCatalogStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	channels, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	catalog := cp.ModelCatalog{Models: []cp.ModelOption{}}
	for _, channel := range channels.Channels {
		for _, item := range channel.Models {
			if analytics.NormalizeCapability(item.Capability) != string(capability) {
				continue
			}
			label := kernel.FirstNonEmpty(item.DisplayName, item.ModelKey)
			if name := strings.TrimSpace(kernel.FirstNonEmpty(channel.DisplayName, channel.Name)); name != "" {
				label = name + " · " + label
			}
			catalog.Models = append(catalog.Models, cp.ModelOption{
				Selection: cp.ModelSelection{ChannelID: channel.ID, ModelKey: item.ModelKey}, Capability: capability,
				Label: label, BillingMode: item.PricingMode, Available: item.Available,
			})
		}
	}
	frontend, err := s.Platform().FeatureEnabled(FeatureFrontendModels)
	if err != nil || !frontend {
		return catalog, err
	}
	raw, err = s.ModelRuntime.PublicLogicalModelsStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	var logical []logicalmodel.PublicLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &logical); err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	for _, item := range logical {
		if analytics.NormalizeCapability(item.Capability) != string(capability) {
			continue
		}
		catalog.Models = append(catalog.Models, cp.ModelOption{
			Selection: cp.ModelSelection{LogicalModelID: item.ID}, Capability: capability,
			Label: kernel.FirstNonEmpty(item.Name, item.Code), BillingMode: item.BillingMode, Available: true,
		})
	}
	return catalog, nil
}

func (s *Service) PrepareCanvasStoryboardInput(ctx context.Context, txRepo *repository.Repository, p identity.Principal, doc commands.Document, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
	return prepareCanvasStoryboardInput(ctx, txRepo, p, doc, req)
}

func RenderFFmpegBinary() (string, error) { return renderFfmpegBinary() }

func ProbeHasAudioStream(ctx context.Context, path string) (bool, error) {
	return probeHasAudioStream(ctx, path)
}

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

// HostRepository exposes the configured root repository to the composition root.
// Transaction writers must continue to use the repository supplied by their caller.
func (s *Service) HostRepository() *repository.Repository {
	if s == nil {
		return nil
	}
	return s.repo
}
