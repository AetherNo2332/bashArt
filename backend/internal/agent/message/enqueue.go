// Admission validates the incoming message, freezes its replay identity, and
// inserts it under the existing conversation transaction before dispatch.
package message

import (
	"encoding/json"
	"errors"
	"math"
	agentqueue "yingce/backend/internal/agent/queue"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) SendAgentConversationMessage(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	return s.Send(userID, conversationID, input)
}

func (s *Service) Send(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.RequireOwner(userID, conversationID); err != nil {
		return nil, err
	}
	if err := s.validateSend(userID, &input); err != nil {
		return nil, err
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	definitionID, err := s.scope.AuthorizeMessage(userID, input.Request)
	if err != nil {
		return nil, Error(err)
	}
	row, err := queuedMessage(input, userID, conversationID)
	if err != nil {
		return nil, err
	}
	err = s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		if latest.AgentDefinitionID != "" && latest.AgentDefinitionID != definitionID {
			return kernel.Forbidden("Agent 配置与会话归属不一致")
		}
		return enqueueAgentConversationMessage(tx, userID, conversationID, input, policy, row, q, latest)
	})
	if err != nil {
		return nil, Error(err)
	}
	if row.Status == "queued" {
		if _, err = s.DispatchConversation(userID, conversationID); err != nil {
			return nil, err
		}
	}
	s.Wake()
	return s.Receipt(userID, conversationID, row.ID)
}

func (s *Service) validateSend(userID string, input *AgentConversationMessageRequest) error {
	if err := s.scope.NormalizeAgentRequestScope(userID, &input.Request); err != nil {
		return err
	}
	if input.Mode != "interject" && input.Mode != "queue" {
		return kernel.BadAuthRequest("发送方式无效")
	}
	if err := s.validateMessageRequest(input); err != nil {
		return err
	}
	if err := agentruntime.ValidateIdentifier(input.ExpectedRunID, "当前轮次", 80); err != nil {
		return err
	}
	if input.ReplyToQuestionID != "" && (input.Mode != "interject" || agentruntime.ValidateIdentifier(input.ReplyToQuestionID, "问题标识", 160) != nil) {
		return kernel.BadAuthRequest("问题回答关联无效")
	}
	return nil
}

func queuedMessage(input AgentConversationMessageRequest, userID, conversationID string) (*model.AgentQueuedMessage, error) {
	fingerprintInput := input
	if ScopeOf(input.Request).Type == "canvas" {
		fingerprintInput.Request.Scope = nil
	}
	raw, err := json.Marshal(fingerprintInput)
	if err != nil {
		return nil, err
	}
	if input.DeferUntilNextTurn {
		raw = append(raw, []byte("\ndeferUntilNextTurn=true")...)
	}
	digest := agentqueue.Digest(raw)
	requestJSON, err := json.Marshal(input.Request)
	if err != nil {
		return nil, err
	}
	return &model.AgentQueuedMessage{ID: agentqueue.MessageID("am", userID, input.Request.IdempotencyKey), UserID: userID, CanvasID: input.Request.CanvasID, ConversationID: conversationID, IdempotencyKey: input.Request.IdempotencyKey, Fingerprint: digest, Mode: input.Mode, RequestJSON: string(requestJSON), Prompt: input.Request.Prompt, ReplyToQuestionID: input.ReplyToQuestionID}, nil
}

func enqueueAgentConversationMessage(tx Store, userID, conversationID string, input AgentConversationMessageRequest, policy Policy, row *model.AgentQueuedMessage, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
	prior, lookup := tx.AgentMessageByKey(userID, row.IdempotencyKey)
	if lookup == nil {
		if err := agentqueue.MatchReplay(prior.Fingerprint, prior.ConversationID, row.Fingerprint, conversationID); err != nil {
			return ErrCreationConflict
		}
		*row = *prior
		return nil
	}
	if !errors.Is(lookup, ErrNotFound) {
		return lookup
	}
	immediateInterjection, err := prepareAgentMessageDelivery(tx, userID, conversationID, &input, row, q, latest)
	if err != nil {
		return err
	}
	if input.Request.SkillMountChange != nil && !input.InheritRunConfiguration {
		if err := storeAgentMessageSkillMountOrigin(row, latest.ID); err != nil {
			return err
		}
	}
	incoming := len(row.RequestJSON) + len(row.Prompt) + len(row.Fingerprint)
	if immediateInterjection {
		incoming = len(row.Fingerprint)
	}
	if err = tx.ValidateGrowth(userID, int64(incoming), policy); err != nil {
		return err
	}
	conversationLimit, userLimit := policy.Task.AgentMaxQueuedMessagesPerConversation, policy.Task.AgentMaxQueuedMessagesPerUser
	// Immediate receipts and the single explicit answer must remain usable
	// when the ordinary task queue is full; answers are unique per question.
	if immediateInterjection || input.ReplyToQuestionID != "" {
		conversationLimit, userLimit = math.MaxInt, math.MaxInt
	}
	if err = tx.InsertAgentQueuedMessage(row, q, conversationLimit, userLimit); err != nil {
		return err
	}
	if immediateInterjection {
		if err = tx.Interject(userID, latest.ID, row.ID, row.Prompt); err != nil {
			return err
		}
		if err = tx.FinishAgentQueuedMessage(row, "interjected", latest.ID); err != nil {
			return err
		}
		return tx.SaveAgentConversationQueue(q)
	}
	return nil
}
