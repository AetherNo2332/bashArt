package service

import (
	"yingce/backend/internal/agent/capabilitiesview"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/agent/sessionskill"
	agentskill "yingce/backend/internal/agent/skill"
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/app"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/websearch"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/skills/defaults"
)

// Agent 稳定导入面：已迁出类型直指 owner，运行态兼容类型暂由 app 提供。

type (
	AgentAvailability                    = agentscheduler.AgentAvailability
	AgentSkillDefaultsSummary            = defaults.AgentSkillDefaultsSummary
	AgentCapabilitiesView                = capabilitiesview.AgentCapabilitiesView
	CloudAgentSkillUsage                 = sessionskill.Usage
	CloudAgentPendingDirectorPreviewPage = app.CloudAgentPendingDirectorPreviewPage
	CloudAgentRun                        = app.CloudAgentRun
	PiCheckpointMessageOutcome           = app.PiCheckpointMessageOutcome
	PiNativeCompactionModelView          = app.PiNativeCompactionModelView
	PiWorkerRecoveryView                 = app.PiWorkerRecoveryView

	AgentConversationSelector      = agentruntime.AgentConversationSelector
	AgentBusinessScope             = agentruntime.BusinessScope
	AgentSchedulerUpdate           = agentscheduler.AgentSchedulerUpdate
	AgentSkillDefaultItem          = defaults.AgentSkillDefaultItem
	AgentSharedPreferences         = model.AgentSharedPreferences
	AgentWebSearchSettingRequest   = websearch.AgentWebSearchSettingRequest
	PublicAgentWebSearchSetting    = websearch.PublicAgentWebSearchSetting
	AgentWorkspaceView             = agentworkspace.View
	CharacterListPage              = projectapplication.CharacterListPage
	CloudAgentPermissionResult     = sessioncontrol.PermissionResult
	PiAgentSnapshot                = app.PiAgentSnapshot
	PiContextCompactionCommit      = app.PiContextCompactionCommit
	PiContextCompactionStart       = app.PiContextCompactionStart
	PiContextCompactionView        = app.PiContextCompactionView
	PiMessageCheckpoint            = pi.MessageCheckpoint
	PiModelStepRequest             = app.PiModelStepRequest
	PiModelStepView                = app.PiModelStepView
	PiNativeCompactionComplete     = app.PiNativeCompactionComplete
	PiNativeCompactionModelRequest = app.PiNativeCompactionModelRequest
	PiRuntimePhaseRequest          = agentscheduler.RuntimePhaseRequest
	PiSkillFileRequest             = app.PiSkillFileRequest
	PiSkillReadPage                = app.PiSkillReadPage
	PiSkillSnapshot                = agentskill.NativeSnapshot
	PiToolBatchRequest             = app.PiToolBatchRequest
	PiToolReceipt                  = app.PiToolReceipt
	PiTurnDecision                 = app.PiTurnDecision
	PiWorkerRecoveryRequest        = app.PiWorkerRecoveryRequest
)
