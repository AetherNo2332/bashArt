package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"sync"
	"time"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/audit"
	"yingce/backend/internal/auth"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/channeladmin"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/generation"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
	"yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	tasks "yingce/backend/internal/task/canvasbinding"
	taskruntime "yingce/backend/internal/task/runtime"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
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
	return s.DecryptTaskInputJSON(raw)
}
func (s *Service) ProjectEnsureDramaCanvasBudget(projectID string) error {
	if s == nil || s.DramaApplication == nil {
		return errors.New("drama runtime unavailable")
	}
	return s.DramaApplication.CheckCanvasBudget(projectID)
}
func (s *Service) ProjectCharacterTaskLocker() sync.Locker { return &s.characterTaskMu }
func (s *Service) ProjectLog(userID, taskID, level, message, detail string) error {
	if s == nil || s.repo == nil {
		return taskapp.ErrUnavailable
	}
	traceID, requestID := "", ""
	if taskID != "" {
		if value, err := s.repo.Task(taskID); err == nil {
			traceID, requestID = value.TraceID, value.RequestID
		}
	}
	return s.repo.Create(&model.TaskLog{ID: kernel.NewID(), UserID: userID, TaskID: taskID, TraceID: traceID, RequestID: requestID, Level: level, Message: message, Payload: taskapp.TruncateLogPayload(detail, taskLogPayloadLimit)})
}

func (s *Service) SettingsEncryptionKey() ([]byte, error) {
	if s == nil || s.SettingsSecrets == nil {
		return nil, secret.ErrUnavailable
	}
	return s.SettingsSecrets.Key()
}

func (s *Service) TaskBillingRuntime() *taskruntime.BillingCoordinator {
	return s.taskBilling()
}

func (s *Service) PrepareCanvasStoryboardInput(ctx context.Context, txRepo *repository.Repository, p identity.Principal, doc commands.Document, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
	if s == nil || txRepo == nil || s.AgentStoryboardTasks == nil {
		return tasks.TaskRequest{}, canvasapp.ErrUnavailable
	}
	host, err := s.AgentStoryboardTasks(txRepo)
	if err != nil {
		return tasks.TaskRequest{}, err
	}
	if host == nil {
		return tasks.TaskRequest{}, canvasapp.ErrUnavailable
	}
	document, err := json.Marshal(doc)
	if err != nil {
		return tasks.TaskRequest{}, err
	}
	request, err := json.Marshal(req)
	if err != nil {
		return tasks.TaskRequest{}, err
	}
	raw, err := host.PrepareInput(ctx, p, document, request)
	if err != nil {
		return tasks.TaskRequest{}, err
	}
	var result tasks.TaskRequest
	err = json.Unmarshal(raw, &result)
	return result, err
}

func (s *Service) NormalizeUserGroupCode(code string) string {
	return modelaccess.NormalizeUserGroupCode(code)
}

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
	if s.AgentWakeRuntime != nil {
		if err := s.AgentWakeRuntime.Stop(context.Background()); err != nil {
			return err
		}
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
	count := s.concurrencyReadCache.ClearAndCount()
	if s.TextReplayApplication != nil {
		count += s.TextReplayApplication.ClearReplayCache()
	}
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
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.DecryptTaskInputJSON(raw)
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

func (s *Service) initReadCaches() {
	s.readCachesOnce.Do(func() {
		s.concurrencyReadCache = platform.NewBoundedReadCache[string, platform.RuntimeTaskPolicy](1, 1024, 1, 2*time.Second)
	})
}

// Storage admission and resource writers share this process authority.
func (s *Service) ResourceStorageLocker() sync.Locker {
	if s == nil {
		return nil
	}
	return &s.storageMu
}
func (s *Service) PendingStorageBytes(userID string) int64 { return s.pendingStorage[userID] }
func (s *Service) AddPendingStorageBytes(userID string, size int64) {
	if s.pendingStorage == nil {
		s.pendingStorage = make(map[string]int64)
	}
	s.pendingStorage[userID] += size
}
func (s *Service) DecreasePendingStorageBytes(userID string, size int64) {
	remaining := s.pendingStorage[userID] - size
	if remaining > 0 {
		s.pendingStorage[userID] = remaining
	} else {
		delete(s.pendingStorage, userID)
	}
}
func (s *Service) ResourceWorkerID() string { return s.workerID }

func (s *Service) ResourceSigningKey() ([]byte, error) { return s.SettingsEncryptionKey() }
func (s *Service) EncryptSettingSecret(value string) (string, error) {
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.EncryptSettingSecret(value)
}
func (s *Service) DecryptSettingSecret(value string) (string, error) {
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.DecryptSettingSecret(value)
}
func (s *Service) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.SettingsSecrets == nil {
		return nil, secret.ErrUnavailable
	}
	return s.SettingsSecrets.ProtectTaskSecretsRaw(raw)
}

func (s *Service) WorkerRuntime() *platform.Worker { return s.backgroundWorkers() }
func (s *Service) SetDomainWorkerStarters(starters ...func()) {
	s.domainWorkerStarters = append([]func(){}, starters...)
}
func (s *Service) AddDomainWorkerStarters(starters ...func()) {
	s.domainWorkerStarters = append(s.domainWorkerStarters, starters...)
}

func (s *Service) Auth() *auth.Service {
	if s == nil {
		return nil
	}
	return s.AuthApplication
}
func (s *Service) SMS() *sms.Service {
	if s == nil {
		return nil
	}
	return s.sms
}
func (s *Service) ConfigureIdentity(a *auth.Service, delivery *sms.Service) {
	s.AuthApplication, s.sms = a, delivery
}
func (s *Service) PluginRuntime() *plugincenter.Runtime {
	if s == nil {
		return nil
	}
	return s.pluginRuntime
}
func (s *Service) ConfigurePluginRuntime(runtime *plugincenter.Runtime, err error) {
	s.pluginRuntime, s.pluginRuntimeErr = runtime, err
}
func (s *Service) ConfigureMediaIngestor(ingestor *assets.MediaIngestor) { s.MediaIngestor = ingestor }
func (s *Service) SetTaskWorkerDelivery(d task.WorkerDelivery)           { s.taskWorkerDelivery = d }
func (s *Service) TaskWorkerDelivery() task.WorkerDelivery {
	if s == nil {
		return nil
	}
	return s.taskWorkerDelivery
}

func (s *Service) wakeTaskDispatcher() {
	if s == nil || s.taskDispatcherWake == nil {
		return
	}
	select {
	case s.taskDispatcherWake <- struct{}{}:
	default:
	}
}
func (s *Service) TaskDispatcherWake() <-chan struct{} { return s.taskDispatcherWake }

func (s *Service) GenerationEngine() *generation.Engine {
	if s == nil || s.GenerationExecution == nil {
		return nil
	}
	return s.GenerationExecution.Engine()
}
func (s *Service) ReadArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	return s.readArkPrivateAssetSetting()
}
func (s *Service) ProviderResourceURL(row *model.Resource, expiry time.Time) (string, error) {
	if s == nil || s.ResourceService == nil {
		return "", resource.ErrUnavailable
	}
	return s.ResourceService.ProviderResourceURL(row, expiry)
}

func (s *Service) SyncResourceToArkPrivateAsset(ctx context.Context, actor *model.User, resourceID string) (*ark.SyncResult, error) {
	if s == nil || s.ArkRuntime == nil || actor == nil {
		return nil, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, err
	}
	return s.ArkRuntime.SyncResource(ctx, actor.ID, resourceID)
}

func (s *Service) ConfigureGenerationTextStreaming(ctx context.Context, taskType, userID string, input *generation.Input) (func(), error) {
	if input == nil || input.Mode != "text" || !strings.HasPrefix(taskType, "canvas_text") {
		return nil, nil
	}
	requested := input.TextOptions.Stream == nil || *input.TextOptions.Stream
	supported := input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Text == nil || input.Config.CapabilityConfig.Text.Streaming == nil || *input.Config.CapabilityConfig.Text.Streaming
	input.StreamText = requested && supported
	if !input.StreamText {
		return nil, nil
	}
	if s == nil || (input.AgentRequests == nil && s.TextReplayApplication == nil) {
		return nil, taskapp.ErrReplayUnavailable
	}
	if input.AgentRequests != nil && s.repo == nil {
		return nil, taskapp.ErrReplayUnavailable
	}
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	taskID := metadata.TaskID
	var output *text.Publisher
	var reasoning *text.Publisher
	if input.AgentRequests != nil {
		output = newCloudAgentStreamPublisher(s, userID, taskID, "assistant_delta")
		reasoning = newCloudAgentStreamPublisher(s, userID, taskID, "reasoning_delta")
		input.OnReasoningDelta = reasoning.Publish
	} else {
		output = text.NewPublisher(text.PublisherOptions{Append: func(delta string) error {
			_, err := s.AppendTaskTextDelta(userID, taskID, delta)
			return err
		}, Warn: func(err error) { _ = s.ProjectLog(userID, taskID, "warn", "文本流持久化已降级", err.Error()) }})
	}
	input.OnTextDelta = output.Publish
	return func() {
		if reasoning != nil {
			reasoning.Close()
		}
		output.Close()
	}, nil
}

const AgentPlatformBusinessType = platform.AgentPlatformBusinessType
const AgentPlatformSelfScopeID = platform.AgentPlatformSelfScopeID

var NormalizeAgentBusinessScope = platform.NormalizeAgentBusinessScope
var PublicAgentBusinessScope = platform.PublicAgentBusinessScope

func normalizeAgentRequestScope(userID string, req *CloudAgentRequest) error {
	if req == nil || req.Scope == nil {
		return nil
	}
	scope, err := platform.NormalizeAgentBusinessScope(userID, *req.Scope)
	if err != nil {
		return err
	}
	req.Scope = &scope
	return nil
}
func (s *Service) NormalizeAgentRequestScope(userID string, req *CloudAgentRequest) error {
	return normalizeAgentRequestScope(userID, req)
}
func (s *Service) NormalizeAgentConversationSelector(userID string, selector AgentConversationSelector) (AgentConversationSelector, error) {
	scope, err := platform.NormalizeAgentBusinessScope(userID, selector.Scope)
	if err != nil {
		return AgentConversationSelector{}, err
	}
	selector.Scope = scope
	return selector, nil
}

func (s *Service) CanvasCommandServices() (*commands.Service, *tasks.Service) {
	if s == nil {
		return nil, nil
	}
	return s.canvasCommands, s.canvasTasks
}
func (s *Service) CanvasCommandServicesStrict() (*commands.Service, *tasks.Service, error) {
	if s == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	if s.canvasCommandErr != nil {
		return nil, nil, s.canvasCommandErr
	}
	if s.repo == nil {
		return nil, nil, commands.ErrRepositoryRequired
	}
	if s.canvasCommands == nil || s.canvasTasks == nil || s.canvasResultSink == nil || s.canvasResultRouter == nil || s.canvas == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	return s.canvasCommands, s.canvasTasks, nil
}
func (s *Service) CanvasTaskResultSink() (*canvasadapter.ResultSink, error) {
	if s == nil {
		return nil, canvasapp.ErrUnavailable
	}
	if s.canvasResultSink == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return s.canvasResultSink, nil
}
