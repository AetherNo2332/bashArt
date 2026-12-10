package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

	"sync"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/ark"

	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/channeladmin"

	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"

	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	projectmod "yingce/backend/internal/project"

	"yingce/backend/internal/repository"

	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"

	taskapp "yingce/backend/internal/task/application"
	tasks "yingce/backend/internal/task/canvasbinding"
	taskruntime "yingce/backend/internal/task/runtime"
)

func (s *Host) BillingFailureRequiresReview(orderID, taskID string, err error) bool {
	if s == nil {
		return true
	}
	return s.taskBilling().BillingFailureRequiresReview(orderID, taskID, err)
}

func (s *Host) WakeTaskDispatcher() { s.wakeTaskDispatcher() }

func (s *Host) Projects() *projectmod.Service { return s.ProjectLegacy }

func (s *Host) ProjectDecryptTaskInputJSON(raw string) (string, error) {
	return s.DecryptTaskInputJSON(raw)
}

func (s *Host) ProjectEnsureDramaCanvasBudget(projectID string) error {
	if s == nil || s.DramaApplication == nil {
		return errors.New("drama runtime unavailable")
	}
	return s.DramaApplication.CheckCanvasBudget(projectID)
}

func (s *Host) ProjectCharacterTaskLocker() sync.Locker { return &s.characterTaskMu }

func (s *Host) ProjectLog(userID, taskID, level, message, detail string) error {
	if s == nil || s.repo == nil {
		return taskapp.ErrUnavailable
	}
	return taskapp.AppendProjectLog(taskapp.ProjectLogPorts{
		Task:   s.repo.Task,
		Append: func(row *model.TaskLog) error { return s.repo.Create(row) },
	}, userID, taskID, level, message, detail)
}

func (s *Host) SettingsEncryptionKey() ([]byte, error) {
	if s == nil || s.SettingsSecrets == nil {
		return nil, secret.ErrUnavailable
	}
	return s.SettingsSecrets.Key()
}

func (s *Host) TaskBillingRuntime() *taskruntime.BillingCoordinator {
	return s.taskBilling()
}

func (s *Host) PrepareCanvasStoryboardInput(ctx context.Context, txRepo *repository.Repository, p identity.Principal, doc commands.Document, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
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

func (s *Host) NormalizeUserGroupCode(code string) string {
	return modelaccess.NormalizeUserGroupCode(code)
}

var publishSettingsKey = storage.PublishSettingsKey

type platformHost struct {
	svc *Host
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

func (s *Host) Platform() *platform.Service {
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

func (s *Host) ValidateRuntime() error {
	if s == nil {
		return errors.New("bootstrap host required")
	}
	if s.pluginRuntimeErr != nil {
		return s.pluginRuntimeErr
	}
	return s.runtimeErr
}

func (s *Host) Close() error {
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

type OSSSettingRequest = settingsapp.OSSSettingRequest

type PublicOSSSetting = settingsapp.PublicOSSSetting

type AgentWebSearchSettingRequest = websearch.AgentWebSearchSettingRequest

type PublicAgentWebSearchSetting = websearch.PublicAgentWebSearchSetting

type agentWebSearchSettingValue = websearch.SettingValue

type ArkPrivateAssetSettingRequest = ark.SettingRequest

type PublicArkPrivateAssetSetting = ark.PublicSetting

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

func (s *Host) readUserOSSSetting(id string) (*model.UserOSSSetting, storage.Settings, error) {
	if s == nil {
		return nil, storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.LoadUserSetting(id)
}

func (s *Host) readUserOSSSettingByID(user, id string) (*model.UserOSSSetting, storage.Settings, error) {
	if s == nil {
		return nil, storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.LoadUserSettingByID(user, id)
}

func (s *Host) encryptOSSSettingSecrets(v storage.Settings) (storage.Settings, error) {
	if s == nil {
		return storage.Settings{}, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.EncryptStorageSetting(v)
}

func (s *Host) decryptOSSSettingSecrets(v *storage.Settings) (bool, error) {
	if s == nil {
		return false, settingsapp.ErrUnavailable
	}
	return s.OSSSettings.DecryptStorageSetting(v)
}

func (s *Host) agentWebSearchEnabled() (bool, error) {
	if s == nil {
		return false, websearch.ErrUnavailable
	}
	return s.AgentSearchSettings.Enabled()
}

func (s *Host) readArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.Setting{}, ark.ErrUnavailable
	}
	if e := s.ArkRuntime.Ready(); e != nil {
		return nil, ark.Setting{}, e
	}
	return s.ArkRuntime.LoadSetting()
}

func (s *Host) RequireAdmin(actor *model.User) error { return channeladmin.RequireAdmin(actor) }

func (s *Host) appendAdminAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	event, err := channeladmin.NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}

func newAdminAuditEvent(actor *model.User, action, targetType, targetID, summary string, metadata any) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
}

func (s *Host) AgentSkillDefaultsLocker() sync.Locker {
	if s == nil {
		return nil
	}
	return &s.agentSkillDefaultsMu
}

func (s *Host) ConfigureUpdateManager(manager updateadmin.UpdateManager) {
	s.updateManager = manager
	if s.AdminUpdates != nil {
		s.AdminUpdates.ConfigureUpdateManager(manager)
	}
}

func (s *Host) ConfiguredUpdateManager() updateadmin.UpdateManager {
	if s == nil {
		return nil
	}
	return s.updateManager
}

func (s *Host) ClearAdminMemoryCaches() int {
	count := 0
	if s.TextReplayApplication != nil {
		count += s.TextReplayApplication.ClearReplayCache()
	}
	if s.ModelRuntime != nil {
		count += s.ModelRuntime.ClearModelCaches()
	}
	return count
}

func (s *Host) PlatformCoordinator() *platform.Coordinator {
	if s == nil {
		return nil
	}
	return s.coordinator
}

func (s *Host) DecryptTaskInputJSON(raw string) (string, error) {
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.DecryptTaskInputJSON(raw)
}

func (s *Host) NewAdminAuditRaw(actor *model.User, action, kind, id, summary string, raw json.RawMessage) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, raw)
}

func (s *Host) AppendAdminAuditRaw(actor *model.User, action, kind, id, summary string, raw json.RawMessage) error {
	return s.appendAdminAudit(actor, action, kind, id, summary, raw)
}

func (s *Host) HostRepository() *repository.Repository {
	if s == nil {
		return nil
	}
	return s.repo
}

func (s *Host) ResourceStorageLocker() sync.Locker {
	if s == nil {
		return nil
	}
	return &s.storageMu
}

func (s *Host) PendingStorageBytes(userID string) int64 { return s.pendingStorage[userID] }

func (s *Host) AddPendingStorageBytes(userID string, size int64) {
	if s.pendingStorage == nil {
		s.pendingStorage = make(map[string]int64)
	}
	s.pendingStorage[userID] += size
}
