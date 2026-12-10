package message

import (
	"context"
	"errors"
	"reflect"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type Request = agentruntime.CloudAgentRequest
type BusinessScope = agentruntime.BusinessScope
type Skill struct {
	ID     string `json:"id"`
	Source string `json:"source,omitempty"`
}
type Admission struct {
	Execution *model.CloudAgentExecution
	Task      *model.Task
	Order     *model.BillingOrder
	Skills    []model.AgentConversationSkill
}
type Policy struct {
	Task     struct{ ActiveTaskLimit, AgentMaxQueuedMessagesPerConversation, AgentMaxQueuedMessagesPerUser int }
	Resource struct{ TaskCount, TaskDataGB int64 }
}
type StorageUsage struct{ TaskBytes int64 }
type Store interface {
	AgentGenerationBatch(userID, id string) (*model.AgentGenerationBatch, error)
	AgentGenerationBatchTasks(userID, batchID string) ([]model.AgentGenerationBatchTask, error)
	ReadyAgentGenerationBatches(limit int) ([]model.AgentGenerationBatch, error)
	TouchReadyAgentGenerationBatch(userID, batchID string) error
	DetachAgentGenerationBatchBySourceRun(userID, sourceRunID string) error
	DetachOrphanAgentGenerationBatches() (int64, error)
	QueueReadyAgentGenerationBatch(userID, batchID, messageID string) (*model.AgentGenerationBatch, error)
	HasAgentMessageQueue() bool
	AgentMessageConversationOwned(userID, conversationID string) (bool, error)
	ClearIdlePausedQueueIfEmpty(userID, conversationID string, queue *model.AgentConversationQueue) (bool, error)
	CommitAgentMessageAdmission(message model.AgentQueuedMessage, admission Admission, activeLimit int, maxTasks, maxBytes int64) error
	WithAgentConversation(userID, conversationID string, fn func(Store, *model.AgentConversationQueue, *model.CloudAgentExecution) error) error
	AgentConversationQueue(userID, conversationID string) (*model.AgentConversationQueue, error)
	SaveAgentConversationQueue(row *model.AgentConversationQueue) error
	AgentMessageByKey(userID, key string) (*model.AgentQueuedMessage, error)
	AgentQueuedMessage(userID, conversationID, id string) (*model.AgentQueuedMessage, error)
	AgentQueuedMessages(userID, conversationID string) ([]model.AgentQueuedMessage, error)
	AgentQueuedMessageForDispatch(userID, conversationID string) (*model.AgentQueuedMessage, error)
	AgentQuestionAnswerPending(userID, conversationID, questionID string) (bool, error)
	InsertAgentQueuedMessage(row *model.AgentQueuedMessage, queue *model.AgentConversationQueue, perConversation, perUser int) error
	UpdateAgentQueuedMessageBody(row *model.AgentQueuedMessage, requestJSON, prompt string) error
	PromoteAgentQueuedMessage(row *model.AgentQueuedMessage) error
	ClaimAgentQueuedMessage(row *model.AgentQueuedMessage, token, parentID string, until time.Time) error
	FinishAgentQueuedMessage(row *model.AgentQueuedMessage, status, runID string) error
	ReleaseAgentMessageClaim(row *model.AgentQueuedMessage, message string, next *time.Time) error
	InvalidateAgentMessageClaims(userID, conversationID string) error
	PendingAgentMessageConversations(limit int) ([]model.AgentConversationQueue, error)
	AgentUISettings(userID string) (*model.AgentUISetting, error)
	SaveAgentUISettings(row *model.AgentUISetting) error
	CloudAgent(userID, id string) (*model.CloudAgentExecution, error)
	UserStorageUsage(userID string) (StorageUsage, error)
	Interject(string, string, string, string) error
	ValidateGrowth(string, int64, Policy) error
}
type AdmissionPort interface {
	PrepareMessageRun(context.Context, string, Request, string, string) (Admission, error)
	FrozenRunRequest(*model.CloudAgentExecution) (Request, error)
}
type ScopePort interface {
	NormalizeAgentRequestScope(string, *Request) error
	AuthorizeMessage(string, Request) (string, error)
	ValidateRequest(*Request, bool) error
}
type RuntimePort interface {
	GoLoop(func(context.Context)) bool
	IsDraining() bool
}
type Service struct {
	store     Store
	admission AdmissionPort
	scope     ScopePort
	runtime   RuntimePort
	policy    func() (Policy, error)
	wake      chan struct{}
}

func New(store Store, admission AdmissionPort, scope ScopePort, runtime RuntimePort, policy func() (Policy, error)) *Service {
	return &Service{store: store, admission: admission, scope: scope, runtime: runtime, policy: policy, wake: make(chan struct{}, 1)}
}
func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Chan, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func (s *Service) Ready() error {
	if s == nil || missing(s.store) || missing(s.admission) || missing(s.scope) || missing(s.runtime) || s.policy == nil {
		return ErrUnavailable
	}
	return nil
}

var ErrUnavailable = errors.New("Agent message runtime unavailable")
var ErrActiveTaskLimit = errors.New("同时进行的任务数已达上限，请等待已有任务完成")
var ErrAgentMessageQuestionPending = errors.New("请先回答当前问题")
var ErrAgentMessageQueueFull = errors.New("待发消息已达到上限")
var ErrAgentMessageStorageLimit = errors.New("账号任务历史容量或数量已达到上限")
var ErrCloudAgentStaleParent = errors.New("对话已有更新，请同步最新一轮后再发送")
var ErrCreationConflict = errors.New("数据已被更新，请刷新后重试")
var ErrInsufficientCredits = errors.New("积分不足，请先充值")
var ErrLogicalModelUnavailable = errors.New("所选模型已停用或不可用，请重新选择")
var ErrNotFound = errors.New("Agent message not found")

func CreationConflict(text string) error { return kernel.NewAppError(409, text) }
func ScopeOf(req Request) BusinessScope {
	if req.Scope != nil {
		return *req.Scope
	}
	return BusinessScope{Type: "canvas", ID: req.CanvasID}
}

// Bound request policy validation remains with its owning request capability.
func (s *Service) validateMessageRequest(input *AgentConversationMessageRequest) error {
	if !input.InheritRunConfiguration {
		return s.scope.ValidateRequest(&input.Request, false)
	}
	incoming := input.Request
	input.Request = Request{CanvasID: incoming.CanvasID, Scope: incoming.Scope, AgentDefinitionID: incoming.AgentDefinitionID, DramaEpisodeID: incoming.DramaEpisodeID, Prompt: incoming.Prompt, IdempotencyKey: incoming.IdempotencyKey, FocusNodeIDs: incoming.FocusNodeIDs, PermissionMode: "request_approval", ReadOnlyProfile: true}
	return s.scope.ValidateRequest(&input.Request, true)
}
func (s *Service) Start() error {
	if err := s.Ready(); err != nil {
		return err
	}
	if !s.runtime.GoLoop(s.loop) {
		return ErrUnavailable
	}
	return nil
}
func (s *Service) RuntimePolicy() (Policy, error) {
	if err := s.Ready(); err != nil {
		return Policy{}, err
	}
	return s.policy()
}
func (s *Service) Wake() {
	if s == nil || s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// No whole checkpoint is decoded or serialized: only request/skill facts are read.
