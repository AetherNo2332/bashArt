package app

import (
	"errors"

	"gorm.io/gorm"
)

// A validated tool call has a durable run/call identity. Replay its existing
// queue receipt before choosing a new ExpectedRunID from a conversation that
// may already have advanced due to that very message. The outer tool-operation
// boundary validates the call arguments; ordinary user POSTs retain their
// original strict queue fingerprint checks.
func (s *Service) sendCloudAgentConversationToolMessage(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	prior, err := s.repo.AgentMessageByKey(userID, input.Request.IdempotencyKey)
	if err == nil {
		if prior.ConversationID != conversationID {
			return nil, creationConflict("会话消息调用已用于其他目标")
		}
		return s.agentMessageReceipt(userID, conversationID, prior.ID)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return s.sendAgentConversationMessage(userID, conversationID, input)
}
