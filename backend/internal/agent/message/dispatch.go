package message

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	agentinterjection "yingce/backend/internal/agent/interjection"
	agentqueue "yingce/backend/internal/agent/queue"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) wakeAgentMessages() {
	s.Wake()
}
func (s *Service) startAgentMessages() {
	_ = s.Start()
}
func (s *Service) DispatchAgentMessages(limit int) (int, error) {
	if err := s.Ready(); err != nil {
		return 0, err
	}
	limit = agentqueue.NormalizeDispatchLimit(limit)
	// 续接入队是尽力而为：某个账号的批次因配额/存储被拒时，它的批次保持 ready
	// 等下一周期，但普通消息和其它账号的续接必须继续派发。真实错误仍然返回给
	// 调用方记录。
	var continuationErr error
	if _, err := s.QueueReadyGenerationContinuations(limit); err != nil {
		continuationErr = err
	}
	queues, err := s.store.PendingAgentMessageConversations(limit)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	for _, q := range queues {
		ok, err := s.DispatchConversation(q.UserID, q.ConversationID)
		if err != nil {
			return dispatched, err
		}
		if ok {
			dispatched++
		}
	}
	return dispatched, continuationErr
}

func (s *Service) DispatchConversation(userID, conversationID string) (bool, error) {
	if err := s.Ready(); err != nil {
		return false, err
	}
	if s.runtime.IsDraining() {
		return false, nil
	}
	var message *model.AgentQueuedMessage
	interjected := false
	err := s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		if latest.CleanupPending {
			return nil
		}
		candidate, err := tx.AgentQueuedMessageForDispatch(userID, conversationID)
		if err != nil || candidate == nil {
			return err
		}
		if q.AwaitingQuestionID != "" && (candidate.ReplyToQuestionID != q.AwaitingQuestionID || q.QuestionRunID != latest.ID) {
			return nil
		}
		if candidate.ReplyToQuestionID != "" && candidate.ReplyToQuestionID != q.AwaitingQuestionID {
			q.Paused = true
			q.PauseReason = "问题已更新，请核对待发回答"
			if err = tx.InvalidateAgentMessageClaims(userID, conversationID); err != nil {
				return err
			}
			return tx.SaveAgentConversationQueue(q)
		}
		if candidate.NextAttemptAt != nil && candidate.NextAttemptAt.After(time.Now()) {
			return nil
		}
		if candidate.Status == "dispatching" && candidate.LeaseUntil != nil && candidate.LeaseUntil.After(time.Now()) {
			return nil
		}
		if !agentruntime.TerminalStatus(latest.Status) {
			var err error
			interjected, err = dispatchAgentMessageInterjection(tx, q, latest, candidate)
			return err
		}
		if err = tx.ClaimAgentQueuedMessage(candidate, kernel.NewID(), latest.ID, time.Now().UTC().Add(time.Minute)); err != nil {
			if errors.Is(err, ErrCreationConflict) {
				return nil
			}
			return err
		}
		if err = tx.SaveAgentConversationQueue(q); err != nil {
			return err
		}
		message = candidate
		return nil
	})
	if err != nil {
		return false, Error(err)
	}
	if message == nil {
		return interjected, nil
	}
	var stored StoredRequest
	err = json.Unmarshal([]byte(message.RequestJSON), &stored)
	var admission Admission
	if err == nil {
		admission, err = s.admission.PrepareMessageRun(context.Background(), userID, stored.CloudAgentRequest, message.DispatchParentID, stored.SkillMountParentID)
	}
	if err == nil && admission.Execution == nil {
		err = CreationConflict("消息身份已被其他请求使用，请核对原运行")
	}
	if err == nil {
		policy, policyErr := s.RuntimePolicy()
		err = policyErr
		if err == nil {
			err = s.store.CommitAgentMessageAdmission(*message, admission, policy.Task.ActiveTaskLimit, policy.Resource.TaskCount, kernel.Gigabytes(policy.Resource.TaskDataGB))
		}
	}
	if err == nil {
		return true, nil
	}
	return false, s.RecoverClaim(*message, err)
}

func (s *Service) RecoverClaim(message model.AgentQueuedMessage, cause error) error {
	if err := s.Ready(); err != nil {
		return err
	}
	transient := errors.Is(cause, ErrCreationConflict) || errors.Is(cause, ErrCloudAgentStaleParent) || errors.Is(cause, ErrActiveTaskLimit)
	var appErr *kernel.AppError
	requiresNewConversation := false
	if errors.As(cause, &appErr) {
		requiresNewConversation = appErr.Reason == "agent_context_new_conversation_required"
		transient = !requiresNewConversation && (appErr.Retryable || appErr.Status == 409 || appErr.Status == 429 || appErr.Status >= 500)
	}
	if requiresNewConversation {
		// 旧上下文/旧 compiler 无法续跑：继续按 409 退避只会重复失败；直接终态化队列项。
		transient = false
	}
	if !errors.As(cause, &appErr) && !errors.Is(cause, ErrInsufficientCredits) && !errors.Is(cause, ErrLogicalModelUnavailable) && !errors.Is(cause, ErrAgentMessageStorageLimit) {
		// Infrastructure failures have no admission receipt. Keep the original
		// identity and let the bounded retry schedule reconcile it.
		transient = true
	}
	if message.Attempts >= 6 {
		transient = false
	}
	err := s.store.WithAgentConversation(message.UserID, message.ConversationID, func(tx Store, q *model.AgentConversationQueue, _ *model.CloudAgentExecution) error {
		row, err := tx.AgentQueuedMessage(message.UserID, message.ConversationID, message.ID)
		if err != nil {
			return err
		}
		if row.Status != "dispatching" || row.DispatchToken != message.DispatchToken || row.Revision != message.Revision {
			return nil
		}
		var next *time.Time
		if transient {
			at := time.Now().UTC().Add(agentqueue.RetryDelay(row.Attempts))
			next = &at
		} else if row.Kind != model.AgentQueuedMessageGenerationContinuation || requiresNewConversation {
			q.Paused = true
			q.PauseReason = agentMessageFailureText(cause)
		}
		if err = tx.ReleaseAgentMessageClaim(row, agentMessageFailureText(cause), next); err != nil {
			return err
		}
		if !transient && row.Kind != model.AgentQueuedMessageGenerationContinuation {
			if err = tx.InvalidateAgentMessageClaims(message.UserID, message.ConversationID); err != nil {
				return err
			}
		}
		return tx.SaveAgentConversationQueue(q)
	})
	return Error(err)
}

func agentMessageFailureText(cause error) string {
	switch {
	case errors.Is(cause, ErrInsufficientCredits):
		return "积分不足，请补充额度"
	case errors.Is(cause, ErrLogicalModelUnavailable):
		return "所选模型不可用，请选择模型后重新发送"
	case errors.Is(cause, ErrAgentMessageStorageLimit):
		return "任务历史容量已满，请清理后重试"
	}
	var appErr *kernel.AppError
	if errors.As(cause, &appErr) && appErr.Status >= 400 && appErr.Status < 500 {
		return kernel.TruncateRunes(appErr.Message, 300)
	}
	return "暂时无法发送，请稍后重试"
}

// Pause before choosing the cancellation target. A dispatch which committed
// first becomes the latest target; one still preparing loses its claim token.
func (s *Service) PauseForStop(userID string, run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if !s.store.HasAgentMessageQueue() {
		return run, nil
	}
	conversationID := run.ConversationID
	if conversationID == "" {
		conversationID = run.ID
	}
	var target *model.CloudAgentExecution
	err := s.store.WithAgentConversation(userID, conversationID, func(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		q.Paused = true
		q.PauseReason = "用户停止"
		q.LastSettledRunID = latest.ID
		// A stopped run can never answer its own question; leaving the gate set
		// would block every ordinary continuation after the stop.
		clearStaleQuestion(q, run)
		if err := tx.InvalidateAgentMessageClaims(userID, conversationID); err != nil {
			return err
		}
		if err := tx.SaveAgentConversationQueue(q); err != nil {
			return err
		}
		var err error
		target, err = tx.CloudAgent(userID, latest.ID)
		return err
	})
	return target, Error(err)
}

func dispatchAgentMessageInterjection(tx Store, q *model.AgentConversationQueue, latest *model.CloudAgentExecution, candidate *model.AgentQueuedMessage) (bool, error) {
	userID := latest.UserID
	if candidate.Mode != "interject" || !agentinterjection.Accepting(latest.Status) {
		return false, nil
	}
	var request Request
	var frozen agentMessageRunConfig
	if err := json.Unmarshal([]byte(candidate.RequestJSON), &request); err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(latest.StateJSON), &frozen); err != nil {
		return false, err
	}
	if frozen.newRunReason(request, false) != "" {
		return false, nil
	}
	if err := tx.Interject(userID, latest.ID, candidate.ID, candidate.Prompt); err != nil {
		return false, err
	}
	if err := tx.FinishAgentQueuedMessage(candidate, "interjected", latest.ID); err != nil {
		return false, err
	}
	return true, tx.SaveAgentConversationQueue(q)
}

func (s *Service) loop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if !s.runtime.IsDraining() {
			if _, err := s.DispatchAgentMessages(64); err != nil {
				log.Printf("agent message dispatch: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

func clearStaleQuestion(q *model.AgentConversationQueue, run *model.CloudAgentExecution) bool {
	if q == nil || run == nil || q.AwaitingQuestionID == "" {
		return false
	}
	if q.QuestionRunID != "" {
		if q.QuestionRunID != run.ID {
			return false
		}
	} else if !strings.HasPrefix(q.AwaitingQuestionID, run.ID+":") {
		return false
	}
	q.AwaitingQuestionID = ""
	q.QuestionRunID = ""
	return true
}
