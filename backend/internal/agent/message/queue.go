package message

import (
	"errors"
	agentqueue "yingce/backend/internal/agent/queue"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type AgentConversationMessageRequest struct {
	Mode                    string  `json:"mode"`
	ExpectedRunID           string  `json:"expectedRunId"`
	ReplyToQuestionID       string  `json:"replyToQuestionId,omitempty"`
	InheritRunConfiguration bool    `json:"inheritRunConfiguration,omitempty"`
	Request                 Request `json:"request"`
	DeferUntilNextTurn      bool    `json:"-"`
}

type AgentMessageReceipt struct {
	MessageID      string `json:"messageId"`
	ConversationID string `json:"conversationId"`
	Delivery       string `json:"delivery"`
	RunID          string `json:"runId,omitempty"`
	QueueRevision  int64  `json:"queueRevision"`
}

type AgentMessageQueueView struct {
	model.AgentConversationQueue
	LatestRunID string                     `json:"latestRunId"`
	Items       []model.AgentQueuedMessage `json:"items"`
}

type AgentQueuedMessageUpdate struct {
	Revision int64   `json:"revision"`
	Prompt   *string `json:"prompt,omitempty"`
	Action   string  `json:"action,omitempty"`
}

type AgentMessageQueueUpdate struct {
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
}

type AgentUISetting = model.AgentUISetting

var errAgentQuestionAnswerPending = errors.New("当前问题已收到回答，请等待处理")

var errAgentQuestionStale = errors.New("问题已更新，请刷新后回答")

type StoredRequest struct {
	agentruntime.CloudAgentRequest
	SkillMountParentID string `json:"_skillMountParentId,omitempty"`
}

func Error(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return kernel.NotFound("Agent 对话或待发消息不存在")
	case errors.Is(err, ErrCloudAgentStaleParent):
		return &kernel.AppError{Status: 409, Code: 409, Reason: "agent_conversation_stale_parent", Message: err.Error()}
	case errors.Is(err, ErrAgentMessageQuestionPending):
		return &kernel.AppError{Status: 409, Code: 409, Reason: "agent_question_pending", Message: err.Error()}
	case errors.Is(err, errAgentQuestionAnswerPending):
		return &kernel.AppError{Status: 409, Code: 409, Reason: "agent_question_answer_pending", Message: err.Error()}
	case errors.Is(err, errAgentQuestionStale):
		return &kernel.AppError{Status: 409, Code: 409, Reason: "agent_question_stale", Message: err.Error()}
	case errors.Is(err, ErrCreationConflict):
		return CreationConflict(err.Error())
	case errors.Is(err, ErrAgentMessageQueueFull), errors.Is(err, ErrAgentMessageStorageLimit):
		return kernel.QuotaExceeded(err.Error())
	default:
		return err
	}
}

func agentMessageReceipt(row *model.AgentQueuedMessage, q *model.AgentConversationQueue) *AgentMessageReceipt {
	return &AgentMessageReceipt{MessageID: row.ID, ConversationID: row.ConversationID, Delivery: agentqueue.ReceiptDelivery(row.Status), RunID: row.RunID, QueueRevision: q.Revision}
}

func (s *Service) RequireOwner(userID, conversationID string) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if userID == "" {
		return kernel.Unauthorized("请先登录")
	}
	if err := agentruntime.ValidateIdentifier(conversationID, "会话 ID", 80); err != nil {
		return err
	}
	owned, err := s.store.AgentMessageConversationOwned(userID, conversationID)
	if err != nil {
		return err
	}
	if !owned {
		return kernel.NotFound("Agent 对话不存在")
	}
	return nil
}

func (s *Service) AgentMessageQueue(userID, conversationID string) (*AgentMessageQueueView, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.RequireOwner(userID, conversationID); err != nil {
		return nil, err
	}
	var result *AgentMessageQueueView
	err := s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		rows, err := tx.AgentQueuedMessages(userID, conversationID)
		if err != nil {
			return err
		}
		result = &AgentMessageQueueView{AgentConversationQueue: *q, LatestRunID: latest.ID, Items: rows}
		return nil
	})
	return result, Error(err)
}

func (s *Service) Receipt(userID, conversationID, id string) (*AgentMessageReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	row, err := s.store.AgentQueuedMessage(userID, conversationID, id)
	if err != nil {
		return nil, Error(err)
	}
	q, err := s.store.AgentConversationQueue(userID, conversationID)
	if err != nil {
		return nil, Error(err)
	}
	return agentMessageReceipt(row, q), nil
}

func (s *Service) AgentUISettings(userID string) (*model.AgentUISetting, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	return s.store.AgentUISettings(userID)
}

func (s *Service) UpdateAgentUISettings(userID string, input model.AgentUISetting) (*model.AgentUISetting, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if input.Revision < 0 || (input.DefaultSendMode != "interject" && input.DefaultSendMode != "queue") {
		return nil, kernel.BadAuthRequest("默认发送方式无效")
	}
	input.UserID = userID
	err := s.store.SaveAgentUISettings(&input)
	return &input, Error(err)
}
