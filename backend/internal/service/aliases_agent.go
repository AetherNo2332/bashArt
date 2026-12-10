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
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/websearch"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/skills/defaults"
)

// Stable Agent import names alias their final owners' public DTOs directly.

type (
	AgentAvailability                    = agentscheduler.AgentAvailability
	AgentSkillDefaultsSummary            = defaults.AgentSkillDefaultsSummary
	AgentCapabilitiesView                = capabilitiesview.AgentCapabilitiesView
	CloudAgentSkillUsage                 = sessionskill.Usage
	CloudAgentPendingDirectorPreviewPage = agentruntime.CloudAgentPendingDirectorPreviewPage
	CloudAgentRun                        = agentruntime.CloudAgentRun
	PiCheckpointMessageOutcome           = pi.CheckpointOutcome
	PiNativeCompactionModelView          = pi.NativeModelView
	PiWorkerRecoveryView                 = pi.WorkerRecoveryView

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
	PiAgentSnapshot                = pi.Snapshot
	PiContextCompactionCommit      = pi.CompactionCommitRequest
	PiContextCompactionStart       = pi.CompactionStart
	PiContextCompactionView        = pi.CompactionView
	PiMessageCheckpoint            = pi.MessageCheckpoint
	PiModelStepRequest             = pi.ModelStepRequest
	PiModelStepView                = pi.ModelStepView
	PiNativeCompactionComplete     = pi.NativeComplete
	PiNativeCompactionModelRequest = pi.NativeModelRequest
	PiRuntimePhaseRequest          = agentscheduler.RuntimePhaseRequest
	PiSkillFileRequest             = pi.SkillFileRequest
	PiSkillReadPage                = pi.SkillReadPage
	PiSkillSnapshot                = agentskill.NativeSnapshot
	PiToolBatchRequest             = pi.ToolBatchRequest
	PiToolReceipt                  = pi.ToolReceipt
	PiTurnDecision                 = pi.TurnDecision
	PiWorkerRecoveryRequest        = pi.WorkerRecoveryRequest
)
