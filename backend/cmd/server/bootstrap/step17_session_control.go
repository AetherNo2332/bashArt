package bootstrap

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17SessionControlHooks struct {
	RequireRun func(userID, runID string) error
	Authorize  func(*model.CloudAgentExecution) error
	// Snapshot validates/restores the runtime with canonical/journal intact.
	Snapshot func(*model.CloudAgentExecution, string) (sessioncontrol.Run, error)
	// Apply uses the shared field patch bridge and existing save authority.
	Apply      func(*model.CloudAgentExecution, sessioncontrol.Decision) error
	QueueError func(error) error
}

type step17SessionControlStore struct {
	repo  *repository.Repository
	hooks step17SessionControlHooks
}

var _ sessioncontrol.Store = (*step17SessionControlStore)(nil)

func newStep17SessionControl(repo *repository.Repository, hooks step17SessionControlHooks) (*step17SessionControlStore, error) {
	if repo == nil || hooks.RequireRun == nil || hooks.Authorize == nil || hooks.Snapshot == nil || hooks.Apply == nil || hooks.QueueError == nil {
		return nil, sessioncontrol.ErrUnavailable
	}
	return &step17SessionControlStore{repo: repo, hooks: hooks}, nil
}

func (s *step17SessionControlStore) Control(userID, id string, operation sessioncontrol.Operation, mutate sessioncontrol.Mutation) (sessioncontrol.Decision, error) {
	if s == nil || s.repo == nil || mutate == nil {
		return sessioncontrol.Decision{}, sessioncontrol.ErrUnavailable
	}
	if operation.Kind != "permission" && operation.Kind != "interject" {
		return sessioncontrol.Decision{}, kernel.BadAuthRequest("无效的 Agent 控制操作")
	}
	if err := s.hooks.RequireRun(userID, id); err != nil {
		return sessioncontrol.Decision{}, err
	}
	if operation.Kind != "interject" || !s.repo.HasAgentMessageQueue() {
		return s.mutate(s.repo, userID, id, operation, mutate)
	}
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return sessioncontrol.Decision{}, err
	}
	conversationID := kernel.FirstNonEmpty(run.ConversationID, run.ID)
	var result sessioncontrol.Decision
	err = s.repo.WithAgentConversation(userID, conversationID, func(tx *repository.Repository, queue *model.AgentConversationQueue, latest *model.CloudAgentExecution) error {
		if latest == nil || latest.ID != id {
			return repository.ErrCloudAgentStaleParent
		}
		if queue == nil {
			return sessioncontrol.ErrUnavailable
		}
		if queue.AwaitingQuestionID != "" {
			return repository.ErrAgentMessageQuestionPending
		}
		var mutationErr error
		result, mutationErr = s.mutate(tx, userID, id, operation, mutate)
		return mutationErr
	})
	return result, s.hooks.QueueError(err)
}

func (s *step17SessionControlStore) mutate(repo *repository.Repository, userID, id string, operation sessioncontrol.Operation, mutate sessioncontrol.Mutation) (sessioncontrol.Decision, error) {
	for attempt := 0; attempt < 4; attempt++ {
		run, err := repo.CloudAgent(userID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return sessioncontrol.Decision{}, kernel.NotFound("Agent 运行不存在")
		}
		if err != nil {
			return sessioncontrol.Decision{}, err
		}
		snapshot, err := s.hooks.Snapshot(run, operation.Kind)
		if err != nil {
			return sessioncontrol.Decision{}, err
		}
		if !json.Valid(snapshot.Checkpoint) {
			return sessioncontrol.Decision{}, errors.New("invalid Agent control checkpoint")
		}
		if err := sessioncontrol.CheckPolicy(snapshot, operation); err != nil {
			return sessioncontrol.Decision{}, err
		}
		if operation.Kind == "permission" {
			if err := s.hooks.Authorize(run); err != nil {
				return sessioncontrol.Decision{}, err
			}
		}
		decision, err := mutate(snapshot)
		if err != nil {
			return sessioncontrol.Decision{}, err
		}
		if len(decision.Changes) == 0 && len(decision.Events) == 0 {
			return decision, nil
		}
		err = repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return s.hooks.Apply(current, decision)
		})
		if errors.Is(err, repository.ErrCreationConflict) {
			continue
		}
		if err != nil {
			return sessioncontrol.Decision{}, err
		}
		return decision, nil
	}
	if operation.Kind == "interject" {
		return sessioncontrol.Decision{}, &kernel.AppError{Status: 409, Code: 409, Reason: kernel.ReasonAgentRunStateBusy, Message: "Agent 正在写入运行状态，请重试", Retryable: true}
	}
	return sessioncontrol.Decision{}, &kernel.AppError{Status: 409, Code: 409, Message: "Agent 正在写入运行状态，请重试"}
}

// interjectInStore reuses the exact queue transaction already held by message.Store.
// It must not reacquire a conversation lock or fall back to the root repository.
func (s *step17SessionControlStore) interjectInStore(tx *repository.Repository, userID, runID, messageID, text string) error {
	if s == nil || tx == nil {
		return sessioncontrol.ErrUnavailable
	}
	bound := &step17SessionControlTransaction{control: s, repo: tx}
	_, err := sessioncontrol.Interject(bound, userID, runID, messageID, text)
	return err
}

type step17SessionControlTransaction struct {
	control *step17SessionControlStore
	repo    *repository.Repository
}

func (s *step17SessionControlTransaction) Control(userID, runID string, operation sessioncontrol.Operation, mutate sessioncontrol.Mutation) (sessioncontrol.Decision, error) {
	if s == nil || s.control == nil || s.repo == nil || operation.Kind != "interject" {
		return sessioncontrol.Decision{}, sessioncontrol.ErrUnavailable
	}
	return s.control.mutate(s.repo, userID, runID, operation, mutate)
}
