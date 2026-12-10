// Queue edits, promotion and cancellation retain the caller transaction.
// Helpers never reacquire the conversation lock or use a root store.
package message

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
	agentinterjection "yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) UpdateAgentQueuedMessage(userID, conversationID, id string, input AgentQueuedMessageUpdate) (*AgentMessageReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.RequireOwner(userID, conversationID); err != nil {
		return nil, err
	}
	if input.Revision < 1 || (input.Prompt == nil) == (input.Action == "") || (input.Action != "" && input.Action != "interject") {
		return nil, kernel.BadAuthRequest("请选择编辑或插队")
	}
	if input.Prompt != nil {
		if err := validatePrompt(*input.Prompt, 16000); err != nil {
			return nil, err
		}
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	err = s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		row, err := tx.AgentQueuedMessage(userID, conversationID, id)
		if err != nil {
			return err
		}
		if row.Kind != model.AgentQueuedMessageUser {
			return ErrNotFound
		}
		if row.Revision != input.Revision || row.Status != "queued" {
			return ErrCreationConflict
		}
		if input.Prompt != nil {
			if err := editQueuedPrompt(tx, userID, row, *input.Prompt, policy); err != nil {
				return err
			}
		} else if err := interjectQueuedMessage(tx, userID, row, q, latest); err != nil {
			return err
		}
		return tx.SaveAgentConversationQueue(q)
	})
	if err != nil {
		return nil, Error(err)
	}
	if input.Action == "interject" {
		if _, err = s.DispatchConversation(userID, conversationID); err != nil {
			return nil, err
		}
	}
	s.Wake()
	return s.Receipt(userID, conversationID, id)
}

func editQueuedPrompt(tx Store, userID string, row *model.AgentQueuedMessage, prompt string, policy Policy) error {
	var request StoredRequest
	if err := json.Unmarshal([]byte(row.RequestJSON), &request); err != nil {
		return err
	}
	request.Prompt = strings.TrimSpace(prompt)
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := tx.ValidateGrowth(userID, int64(len(raw)+len(request.Prompt)-len(row.RequestJSON)-len(row.Prompt)), policy); err != nil {
		return err
	}
	if err := tx.UpdateAgentQueuedMessageBody(row, string(raw), request.Prompt); err != nil {
		return err
	}
	return nil
}

func interjectQueuedMessage(tx Store, userID string, row *model.AgentQueuedMessage, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
	if q.AwaitingQuestionID != "" {
		return ErrAgentMessageQuestionPending
	}
	if agentinterjection.Accepting(latest.Status) {
		var request Request
		if err := json.Unmarshal([]byte(row.RequestJSON), &request); err != nil {
			return err
		}
		var frozen agentMessageRunConfig
		if err := json.Unmarshal([]byte(latest.StateJSON), &frozen); err != nil {
			return err
		}
		if reason := frozen.newRunReason(request, false); reason != "" {
			return CreationConflict(reason)
		}
		if utf8.RuneCountInString(row.Prompt) > 4000 {
			return kernel.BadAuthRequest("插话内容超过 4000 字")
		}
		if err := tx.Interject(userID, latest.ID, row.ID, row.Prompt); err != nil {
			return err
		}
		if err := tx.FinishAgentQueuedMessage(row, "interjected", latest.ID); err != nil {
			return err
		}
	} else {
		if err := tx.PromoteAgentQueuedMessage(row); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) CancelAgentQueuedMessage(userID, conversationID, id string, revision int64) (*AgentMessageReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.RequireOwner(userID, conversationID); err != nil {
		return nil, err
	}
	err := s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, _ *model.CloudAgentExecution) error {
		row, err := tx.AgentQueuedMessage(userID, conversationID, id)
		if err != nil {
			return err
		}
		if row.Kind != model.AgentQueuedMessageUser {
			return ErrNotFound
		}
		if row.Revision != revision || row.Status != "queued" {
			return ErrCreationConflict
		}
		if err = tx.FinishAgentQueuedMessage(row, "cancelled", ""); err != nil {
			return err
		}
		// Removing the last pending message must not leave a dead "0 条 · 已暂停".
		if _, err = tx.ClearIdlePausedQueueIfEmpty(userID, conversationID, q); err != nil {
			return err
		}
		return tx.SaveAgentConversationQueue(q)
	})
	if err != nil {
		return nil, Error(err)
	}
	return s.Receipt(userID, conversationID, id)
}

func (s *Service) UpdateAgentMessageQueue(userID, conversationID string, input AgentMessageQueueUpdate) (*AgentMessageQueueView, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.RequireOwner(userID, conversationID); err != nil {
		return nil, err
	}
	if input.Revision < 1 || (input.Action != "pause" && input.Action != "resume") {
		return nil, kernel.BadAuthRequest("队列操作无效")
	}
	err := s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		if q.Revision != input.Revision {
			return ErrCreationConflict
		}
		q.Paused = input.Action == "pause"
		q.PauseReason = ""
		if q.Paused {
			q.PauseReason = "用户暂停"
			if err := tx.InvalidateAgentMessageClaims(userID, conversationID); err != nil {
				return err
			}
		}
		// Resuming after a failed/cancelled turn must not keep an unanswerable
		// explicit-answer gate; a completed question keeps waiting on purpose.
		if input.Action == "resume" && q.AwaitingQuestionID != "" && (latest.Status != "completed" || q.QuestionRunID != latest.ID) {
			q.AwaitingQuestionID = ""
			q.QuestionRunID = ""
		}
		return tx.SaveAgentConversationQueue(q)
	})
	if err != nil {
		return nil, Error(err)
	}
	s.Wake()
	return s.AgentMessageQueue(userID, conversationID)
}
