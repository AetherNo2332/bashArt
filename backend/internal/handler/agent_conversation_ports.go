package handler

import "yingce/backend/internal/service"

type AgentScopePort interface {
	NormalizeAgentConversationSelector(userID string, selector service.AgentConversationSelector) (service.AgentConversationSelector, error)
	NormalizeAgentRequestScope(userID string, req *service.CloudAgentRequest) error
	RequireAgentTargetScope(userID, id string, conversation bool, selector service.AgentConversationSelector) error
}

type AgentUISettingsPort interface {
	AgentUISettings(userID string) (*service.AgentUISetting, error)
	UpdateAgentUISettings(userID string, input service.AgentUISetting) (*service.AgentUISetting, error)
}

type AgentMessageQueuePort interface {
	AgentScopePort
	SendAgentConversationMessage(userID, conversationID string, input service.AgentConversationMessageRequest) (*service.AgentMessageReceipt, error)
	AgentMessageQueue(userID, conversationID string) (*service.AgentMessageQueueView, error)
	UpdateAgentMessageQueue(userID, conversationID string, input service.AgentMessageQueueUpdate) (*service.AgentMessageQueueView, error)
	UpdateAgentQueuedMessage(userID, conversationID, id string, input service.AgentQueuedMessageUpdate) (*service.AgentMessageReceipt, error)
	CancelAgentQueuedMessage(userID, conversationID, id string, revision int64) (*service.AgentMessageReceipt, error)
}
