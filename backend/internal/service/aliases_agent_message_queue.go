package service

import (
	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/model"
)

type (
	AgentConversationMessageRequest = message.AgentConversationMessageRequest
	AgentMessageReceipt             = message.AgentMessageReceipt
	AgentMessageQueueView           = message.AgentMessageQueueView
	AgentQueuedMessageUpdate        = message.AgentQueuedMessageUpdate
	AgentMessageQueueUpdate         = message.AgentMessageQueueUpdate
	AgentUISetting                  = model.AgentUISetting
)
