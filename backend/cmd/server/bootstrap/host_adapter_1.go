package bootstrap

import (
	"context"
	"encoding/json"

	"time"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/resource"

	"yingce/backend/internal/auth"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"

	piStore "yingce/backend/internal/agent/pi/store"
	agentstream "yingce/backend/internal/agent/stream"
	"yingce/backend/internal/generation"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/policysettings/secret"

	"yingce/backend/internal/provider/text"

	"yingce/backend/internal/sms"

	"yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	tasks "yingce/backend/internal/task/canvasbinding"

	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

func (s *Host) DecreasePendingStorageBytes(userID string, size int64) {
	remaining := s.pendingStorage[userID] - size
	if remaining > 0 {
		s.pendingStorage[userID] = remaining
	} else {
		delete(s.pendingStorage, userID)
	}
}

func (s *Host) ResourceWorkerID() string { return s.workerID }

func (s *Host) ResourceSigningKey() ([]byte, error) { return s.SettingsEncryptionKey() }

func (s *Host) EncryptSettingSecret(value string) (string, error) {
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.EncryptSettingSecret(value)
}

func (s *Host) DecryptSettingSecret(value string) (string, error) {
	if s == nil || s.SettingsSecrets == nil {
		return "", secret.ErrUnavailable
	}
	return s.SettingsSecrets.DecryptSettingSecret(value)
}

func (s *Host) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.SettingsSecrets == nil {
		return nil, secret.ErrUnavailable
	}
	return s.SettingsSecrets.ProtectTaskSecretsRaw(raw)
}

func (s *Host) WorkerRuntime() *platform.Worker { return s.backgroundWorkers() }

func (s *Host) SetDomainWorkerStarters(starters ...func()) {
	s.domainWorkerStarters = append([]func(){}, starters...)
}

func (s *Host) AddDomainWorkerStarters(starters ...func()) {
	s.domainWorkerStarters = append(s.domainWorkerStarters, starters...)
}

func (s *Host) Auth() *auth.Service {
	if s == nil {
		return nil
	}
	return s.AuthApplication
}

func (s *Host) SMS() *sms.Service {
	if s == nil {
		return nil
	}
	return s.sms
}

func (s *Host) ConfigureIdentity(a *auth.Service, delivery *sms.Service) {
	s.AuthApplication, s.sms = a, delivery
}

func (s *Host) PluginRuntime() *plugincenter.Runtime {
	if s == nil {
		return nil
	}
	return s.pluginRuntime
}

func (s *Host) ConfigurePluginRuntime(runtime *plugincenter.Runtime, err error) {
	s.pluginRuntime, s.pluginRuntimeErr = runtime, err
}

func (s *Host) ConfigureMediaIngestor(ingestor *assets.MediaIngestor) { s.MediaIngestor = ingestor }

func (s *Host) SetTaskWorkerDelivery(d task.WorkerDelivery) { s.taskWorkerDelivery = d }

func (s *Host) TaskWorkerDelivery() task.WorkerDelivery {
	if s == nil {
		return nil
	}
	return s.taskWorkerDelivery
}

func (s *Host) wakeTaskDispatcher() {
	if s == nil || s.taskDispatcherWake == nil {
		return
	}
	select {
	case s.taskDispatcherWake <- struct{}{}:
	default:
	}
}

func (s *Host) TaskDispatcherWake() <-chan struct{} { return s.taskDispatcherWake }

func (s *Host) GenerationEngine() *generation.Engine {
	if s == nil || s.GenerationExecution == nil {
		return nil
	}
	return s.GenerationExecution.Engine()
}

func (s *Host) ReadArkPrivateAssetSetting() (*model.SystemSetting, ark.Setting, error) {
	return s.readArkPrivateAssetSetting()
}

func (s *Host) ProviderResourceURL(row *model.Resource, expiry time.Time) (string, error) {
	if s == nil || s.ResourceService == nil {
		return "", resource.ErrUnavailable
	}
	return s.ResourceService.ProviderResourceURL(row, expiry)
}

func (s *Host) SyncResourceToArkPrivateAsset(ctx context.Context, actor *model.User, resourceID string) (*ark.SyncResult, error) {
	if s == nil || s.ArkRuntime == nil || actor == nil {
		return nil, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, err
	}
	return s.ArkRuntime.SyncResource(ctx, actor.ID, resourceID)
}

func (s *Host) ConfigureGenerationTextStreaming(ctx context.Context, taskType, userID string, input *generation.Input) (func(), error) {
	return text.ConfigureGenerationStreaming(ctx, taskType, userID, input, text.GenerationStreamingPorts{
		ReplayAvailable: s != nil && s.TextReplayApplication != nil,
		AgentAvailable:  s != nil && s.repo != nil,
		Unavailable:     taskapp.ErrReplayUnavailable,
		AppendTask: func(owner, taskID, delta string) error {
			_, err := s.AppendTaskTextDelta(owner, taskID, delta)
			return err
		},
		AppendAgent: func(owner, taskID, kind, delta string) error {
			return agentstream.Append(piStore.StreamStore{Repo: s.repo, Codec: cloudAgentStreamCodec{}}, owner, taskID, kind, delta)
		},
		Warn: func(owner, taskID string, err error) {
			_ = s.ProjectLog(owner, taskID, "warn", "文本流持久化已降级", err.Error())
		},
	})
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

func (s *Host) NormalizeAgentRequestScope(userID string, req *CloudAgentRequest) error {
	return normalizeAgentRequestScope(userID, req)
}

func (s *Host) NormalizeAgentConversationSelector(userID string, selector AgentConversationSelector) (AgentConversationSelector, error) {
	scope, err := platform.NormalizeAgentBusinessScope(userID, selector.Scope)
	if err != nil {
		return AgentConversationSelector{}, err
	}
	selector.Scope = scope
	return selector, nil
}

func (s *Host) CanvasCommandServices() (*commands.Service, *tasks.Service) {
	if s == nil {
		return nil, nil
	}
	return s.canvasCommands, s.canvasTasks
}

func (s *Host) CanvasCommandServicesStrict() (*commands.Service, *tasks.Service, error) {
	if s == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	if s.repo == nil {
		return nil, nil, commands.ErrRepositoryRequired
	}
	if s.canvasCommands == nil || s.canvasTasks == nil || s.canvasResultSink == nil || s.canvasResultRouter == nil || s.canvas == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	return s.canvasCommands, s.canvasTasks, nil
}

func (s *Host) CanvasTaskResultSink() (*canvasadapter.ResultSink, error) {
	if s == nil {
		return nil, canvasapp.ErrUnavailable
	}
	if s.canvasResultSink == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return s.canvasResultSink, nil
}
