package handler

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type AgentSchedulerAdminPort interface {
	AdminAgentSchedulerSetting(*model.User) (*model.AgentSchedulerSetting, error)
	UpdateAgentSchedulerSetting(*model.User, service.AgentSchedulerUpdate) (*model.AgentSchedulerSetting, error)
	AdminAgentSchedulerStatus(*model.User) ([]model.AgentRuntimeStatus, error)
}

type AgentWebSearchAdminPort interface {
	AdminAgentWebSearchSetting(*model.User) (*service.PublicAgentWebSearchSetting, error)
	UpdateAgentWebSearchSetting(*model.User, service.AgentWebSearchSettingRequest) (*service.PublicAgentWebSearchSetting, error)
}

type AgentWorkspacePort interface {
	GetAgentWorkspace(userID, canvasID string) (*service.AgentWorkspaceView, error)
	UpdateAgentWorkspace(userID, canvasID string, revision int64, agentsMD string) (*service.AgentWorkspaceView, error)
}

type AgentWakePort interface {
	AgentWakeSubscription(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func())
	PiWakeEventsForWorker(after int64, userScope string) ([]model.AgentWakeEvent, error)
}

type AgentMemoryDocumentPort interface {
	AgentMemoryDocument(userID string) (service.AgentMemoryDocumentView, error)
	UpdateAgentMemoryDocument(userID string, req service.AgentMemoryDocUpdateRequest) (service.AgentMemoryDocumentView, error)
	UpdateAgentMemoryDocumentSettings(userID string, req service.AgentMemoryDocSettingsRequest) (service.AgentMemoryDocumentView, error)
	AgentMemoryDocumentRevisions(userID, status string, limit int) ([]service.AgentMemoryDocRevisionView, error)
	UndoAgentMemoryRevision(userID, revisionID string) (service.AgentMemoryDocumentView, error)
	DecideAgentMemoryRevision(userID, revisionID string, req service.AgentMemoryDocDecisionRequest) (service.AgentMemoryDocumentView, error)
}

type AgentSharedPreferencesPort interface {
	AgentSharedPreferences(userID string) (service.AgentSharedPreferences, error)
	UpdateAgentSharedPreferences(userID string, prefs service.AgentSharedPreferences) (service.AgentSharedPreferences, error)
}

type AgentMemoryPort interface {
	AgentMemoryDocumentPort
	AgentMemoryAdminPort
}

type AgentMemoryAdminPort interface {
	RequireAdmin(*model.User) error
	AdminAgentMemoryDocuments(userID string, limit int) ([]service.AgentMemoryDocumentAdminView, error)
}

type AgentPorts struct {
	Conversations      AgentConversationPort
	Settings           AgentSettingsPort
	RunCreation        AgentRunCreationPort
	RunControl         AgentRunControlPort
	RunState           AgentRunStatePort
	Approvals          AgentApprovalPort
	Events             AgentEventStreamPort
	Identity           CurrentUserReader
	Scope              AgentScopePort
	Queue              AgentMessageQueuePort
	UISettings         AgentUISettingsPort
	Scheduler          AgentSchedulerAdminPort
	WebSearch          AgentWebSearchAdminPort
	Workspace          AgentWorkspacePort
	Memory             AgentMemoryPort
	Preferences        AgentSharedPreferencesPort
	ToolCount          int
	SupportedToolNames []string
}
