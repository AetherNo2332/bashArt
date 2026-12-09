package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/policysettings/websearch"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/skills/defaults"
)

// 云端 Agent 子系统（fork 维护）的稳定导入面：handler 与 cmd 只经由本包引用 app。

type (
	AgentAvailability                    = app.AgentAvailability
	AgentSkillDefaultsSummary            = defaults.AgentSkillDefaultsSummary
	AgentCapabilitiesView                = app.AgentCapabilitiesView
	CloudAgentSkillUsage                 = app.CloudAgentSkillUsage
	CloudAgentPendingDirectorPreviewPage = app.CloudAgentPendingDirectorPreviewPage
	CloudAgentRun                        = app.CloudAgentRun
	PiCheckpointMessageOutcome           = app.PiCheckpointMessageOutcome
	PiNativeCompactionModelView          = app.PiNativeCompactionModelView
	PiWorkerRecoveryView                 = app.PiWorkerRecoveryView

	AgentConversationSelector      = app.AgentConversationSelector
	AgentBusinessScope             = app.AgentBusinessScope
	AgentSchedulerUpdate           = app.AgentSchedulerUpdate
	AgentSkillDefaultItem          = defaults.AgentSkillDefaultItem
	AgentSharedPreferences         = app.AgentSharedPreferences
	AgentWebSearchSettingRequest   = websearch.AgentWebSearchSettingRequest
	PublicAgentWebSearchSetting    = websearch.PublicAgentWebSearchSetting
	AgentWorkspaceView             = app.AgentWorkspaceView
	CharacterListPage              = projectapplication.CharacterListPage
	CloudAgentPermissionResult     = app.CloudAgentPermissionResult
	PiAgentSnapshot                = app.PiAgentSnapshot
	PiContextCompactionCommit      = app.PiContextCompactionCommit
	PiContextCompactionStart       = app.PiContextCompactionStart
	PiContextCompactionView        = app.PiContextCompactionView
	PiMessageCheckpoint            = app.PiMessageCheckpoint
	PiModelStepRequest             = app.PiModelStepRequest
	PiModelStepView                = app.PiModelStepView
	PiNativeCompactionComplete     = app.PiNativeCompactionComplete
	PiNativeCompactionModelRequest = app.PiNativeCompactionModelRequest
	PiRuntimePhaseRequest          = app.PiRuntimePhaseRequest
	PiSkillFileRequest             = app.PiSkillFileRequest
	PiSkillReadPage                = app.PiSkillReadPage
	PiSkillSnapshot                = app.PiSkillSnapshot
	PiToolBatchRequest             = app.PiToolBatchRequest
	PiToolReceipt                  = app.PiToolReceipt
	PiTurnDecision                 = app.PiTurnDecision
	PiWorkerRecoveryRequest        = app.PiWorkerRecoveryRequest
)

const ()
