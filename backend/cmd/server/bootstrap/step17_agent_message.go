package bootstrap

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/agent/message"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	sessioncontrolstore "yingce/backend/internal/agent/sessioncontrol/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type step17AgentMessageStore struct {
	repo      *repository.Repository
	interject func(*repository.Repository, string, string, string, string) error
}

var _ message.Store = (*step17AgentMessageStore)(nil)

func step17AgentMessageError(err error) error {
	if errors.Is(err, repository.ErrActiveTaskLimit) {
		return step17Classify(message.ErrActiveTaskLimit, err)
	}
	if errors.Is(err, repository.ErrAgentMessageQuestionPending) {
		return step17Classify(message.ErrAgentMessageQuestionPending, err)
	}
	if errors.Is(err, repository.ErrAgentMessageQueueFull) {
		return step17Classify(message.ErrAgentMessageQueueFull, err)
	}
	if errors.Is(err, repository.ErrAgentMessageStorageLimit) {
		return step17Classify(message.ErrAgentMessageStorageLimit, err)
	}
	if errors.Is(err, repository.ErrCloudAgentStaleParent) {
		return step17Classify(message.ErrCloudAgentStaleParent, err)
	}
	if errors.Is(err, repository.ErrCreationConflict) {
		return step17Classify(message.ErrCreationConflict, err)
	}
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return step17Classify(message.ErrInsufficientCredits, err)
	}
	if errors.Is(err, repository.ErrLogicalModelUnavailable) {
		return step17Classify(message.ErrLogicalModelUnavailable, err)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step17Classify(message.ErrNotFound, err)
	}
	return err
}
func (s *step17AgentMessageStore) AgentGenerationBatch(userID, id string) (*model.AgentGenerationBatch, error) {
	v, err := s.repo.AgentGenerationBatch(userID, id)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentGenerationBatchTasks(userID, batchID string) ([]model.AgentGenerationBatchTask, error) {
	v, err := s.repo.AgentGenerationBatchTasks(userID, batchID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) ReadyAgentGenerationBatches(limit int) ([]model.AgentGenerationBatch, error) {
	v, err := s.repo.ReadyAgentGenerationBatches(limit)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) TouchReadyAgentGenerationBatch(userID, batchID string) error {
	return step17AgentMessageError(s.repo.TouchReadyAgentGenerationBatch(userID, batchID))
}
func (s *step17AgentMessageStore) DetachAgentGenerationBatchBySourceRun(userID, sourceRunID string) error {
	return step17AgentMessageError(s.repo.DetachAgentGenerationBatchBySourceRun(userID, sourceRunID))
}
func (s *step17AgentMessageStore) DetachOrphanAgentGenerationBatches() (int64, error) {
	v, err := s.repo.DetachOrphanAgentGenerationBatches()
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) QueueReadyAgentGenerationBatch(userID, batchID, messageID string) (*model.AgentGenerationBatch, error) {
	v, err := s.repo.QueueReadyAgentGenerationBatch(userID, batchID, messageID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) HasAgentMessageQueue() bool { return s.repo.HasAgentMessageQueue() }
func (s *step17AgentMessageStore) AgentMessageConversationOwned(userID, conversationID string) (bool, error) {
	v, err := s.repo.AgentMessageConversationOwned(userID, conversationID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) ClearIdlePausedQueueIfEmpty(userID, conversationID string, queue *model.AgentConversationQueue) (bool, error) {
	v, err := s.repo.ClearIdlePausedQueueIfEmpty(userID, conversationID, queue)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) CommitAgentMessageAdmission(row model.AgentQueuedMessage, admission message.Admission, activeLimit int, maxTasks, maxBytes int64) error {
	return step17AgentMessageError(s.repo.CommitAgentMessageAdmission(row, repository.CloudAgentAdmission{Execution: admission.Execution, Task: admission.Task, Order: admission.Order, Skills: admission.Skills}, activeLimit, maxTasks, maxBytes))
}
func (s *step17AgentMessageStore) AgentConversationQueue(userID, conversationID string) (*model.AgentConversationQueue, error) {
	v, err := s.repo.AgentConversationQueue(userID, conversationID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) SaveAgentConversationQueue(row *model.AgentConversationQueue) error {
	return step17AgentMessageError(s.repo.SaveAgentConversationQueue(row))
}
func (s *step17AgentMessageStore) AgentMessageByKey(userID, key string) (*model.AgentQueuedMessage, error) {
	v, err := s.repo.AgentMessageByKey(userID, key)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentQueuedMessage(userID, conversationID, id string) (*model.AgentQueuedMessage, error) {
	v, err := s.repo.AgentQueuedMessage(userID, conversationID, id)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentQueuedMessages(userID, conversationID string) ([]model.AgentQueuedMessage, error) {
	v, err := s.repo.AgentQueuedMessages(userID, conversationID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentQueuedMessageForDispatch(userID, conversationID string) (*model.AgentQueuedMessage, error) {
	v, err := s.repo.AgentQueuedMessageForDispatch(userID, conversationID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentQuestionAnswerPending(userID, conversationID, questionID string) (bool, error) {
	v, err := s.repo.AgentQuestionAnswerPending(userID, conversationID, questionID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) InsertAgentQueuedMessage(row *model.AgentQueuedMessage, queue *model.AgentConversationQueue, perConversation, perUser int) error {
	return step17AgentMessageError(s.repo.InsertAgentQueuedMessage(row, queue, perConversation, perUser))
}
func (s *step17AgentMessageStore) UpdateAgentQueuedMessageBody(row *model.AgentQueuedMessage, requestJSON, prompt string) error {
	return step17AgentMessageError(s.repo.UpdateAgentQueuedMessageBody(row, requestJSON, prompt))
}
func (s *step17AgentMessageStore) PromoteAgentQueuedMessage(row *model.AgentQueuedMessage) error {
	return step17AgentMessageError(s.repo.PromoteAgentQueuedMessage(row))
}
func (s *step17AgentMessageStore) ClaimAgentQueuedMessage(row *model.AgentQueuedMessage, token, parentID string, until time.Time) error {
	return step17AgentMessageError(s.repo.ClaimAgentQueuedMessage(row, token, parentID, until))
}
func (s *step17AgentMessageStore) FinishAgentQueuedMessage(row *model.AgentQueuedMessage, status, runID string) error {
	return step17AgentMessageError(s.repo.FinishAgentQueuedMessage(row, status, runID))
}
func (s *step17AgentMessageStore) ReleaseAgentMessageClaim(row *model.AgentQueuedMessage, message string, next *time.Time) error {
	return step17AgentMessageError(s.repo.ReleaseAgentMessageClaim(row, message, next))
}
func (s *step17AgentMessageStore) InvalidateAgentMessageClaims(userID, conversationID string) error {
	return step17AgentMessageError(s.repo.InvalidateAgentMessageClaims(userID, conversationID))
}
func (s *step17AgentMessageStore) PendingAgentMessageConversations(limit int) ([]model.AgentConversationQueue, error) {
	v, err := s.repo.PendingAgentMessageConversations(limit)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) AgentUISettings(userID string) (*model.AgentUISetting, error) {
	v, err := s.repo.AgentUISettings(userID)
	return v, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) SaveAgentUISettings(row *model.AgentUISetting) error {
	return step17AgentMessageError(s.repo.SaveAgentUISettings(row))
}
func (s *step17AgentMessageStore) CloudAgent(userID, id string) (*model.CloudAgentExecution, error) {
	v, err := s.repo.CloudAgent(userID, id)
	return v, step17AgentMessageError(err)
}

func (s *step17AgentMessageStore) UserStorageUsage(userID string) (message.StorageUsage, error) {
	v, err := s.repo.UserStorageUsage(userID)
	return message.StorageUsage{TaskBytes: v.TaskBytes}, step17AgentMessageError(err)
}
func (s *step17AgentMessageStore) WithAgentConversation(userID, conversationID string, fn func(message.Store, *model.AgentConversationQueue, *model.CloudAgentExecution) error) error {
	return step17AgentMessageError(s.repo.WithAgentConversation(userID, conversationID, func(tx *repository.Repository, q *model.AgentConversationQueue, run *model.CloudAgentExecution) error {
		return fn(&step17AgentMessageStore{repo: tx, interject: s.interject}, q, run)
	}))
}
func (s *step17AgentMessageStore) Interject(userID, runID, messageID, prompt string) error {
	if s == nil || s.repo == nil || s.interject == nil {
		return sessioncontrol.ErrUnavailable
	}
	return step17AgentMessageError(s.interject(s.repo, userID, runID, messageID, prompt))
}
func (s *step17AgentMessageStore) ValidateGrowth(userID string, incoming int64, policy message.Policy) error {
	usage, err := s.repo.UserStorageUsage(userID)
	if err != nil {
		return step17AgentMessageError(err)
	}
	return taskmod.ValidateTaskDataGrowthQuota(usage, incoming, platform.RuntimeResourcePolicy{TaskDataGB: policy.Resource.TaskDataGB})
}

type step17AgentMessageHost struct{ svc *Host }

var _ message.AdmissionPort = (*step17AgentMessageHost)(nil)
var _ message.ScopePort = (*step17AgentMessageHost)(nil)

func (h *step17AgentMessageHost) PrepareMessageRun(ctx context.Context, userID string, request agentruntime.CloudAgentRequest, parentID, skillOrigin string) (message.Admission, error) {
	v, err := h.svc.PrepareAgentMessageRun(ctx, userID, request, parentID, skillOrigin)
	return v, step17AgentMessageError(err)
}
func (h *step17AgentMessageHost) FrozenRunRequest(run *model.CloudAgentExecution) (agentruntime.CloudAgentRequest, error) {
	return h.svc.FrozenAgentMessageRequest(run)
}
func (h *step17AgentMessageHost) NormalizeAgentRequestScope(userID string, request *agentruntime.CloudAgentRequest) error {
	return h.svc.NormalizeAgentRequestScope(userID, request)
}
func (h *step17AgentMessageHost) AuthorizeMessage(userID string, request agentruntime.CloudAgentRequest) (string, error) {
	return h.svc.AuthorizeAgentMessage(userID, request)
}
func (h *step17AgentMessageHost) ValidateRequest(request *agentruntime.CloudAgentRequest, inherited bool) error {
	return h.svc.ValidateAgentMessageRequest(request, inherited)
}
func newStep17AgentMessage(repo *repository.Repository, svc *Host) (*message.Service, error) {
	if repo == nil || svc == nil || svc.WorkerRuntime() == nil || svc.Platform() == nil {
		return nil, message.ErrUnavailable
	}
	host := &step17AgentMessageHost{svc: svc}
	control, err := sessioncontrolstore.New(repo, step17SessionControlHooks{RequireRun: svc.RequireAgentControlRun, Snapshot: svc.AgentControlSnapshot, Authorize: svc.AuthorizeAgentControlRun, Apply: svc.ApplyAgentControlDecision, QueueError: func(err error) error { return message.Error(step17AgentMessageError(err)) }})
	if err != nil {
		return nil, err
	}
	return message.New(&step17AgentMessageStore{repo: repo, interject: control.InterjectInStore}, host, host, svc.WorkerRuntime(), func() (message.Policy, error) {
		p, err := svc.Platform().RuntimePolicy()
		var v message.Policy
		v.Task.ActiveTaskLimit = p.Task.ActiveTaskLimit
		v.Task.AgentMaxQueuedMessagesPerConversation = p.Task.AgentMaxQueuedMessagesPerConversation
		v.Task.AgentMaxQueuedMessagesPerUser = p.Task.AgentMaxQueuedMessagesPerUser
		v.Resource.TaskCount = p.Resource.TaskCount
		v.Resource.TaskDataGB = p.Resource.TaskDataGB
		return v, err
	}), nil
}
