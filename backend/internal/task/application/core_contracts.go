package application

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskruntime "yingce/backend/internal/task/runtime"
)

var ErrUnavailable = errors.New("task application dependencies unavailable")
var ErrExecutionStateConflict = errors.New("task execution state or lease changed")

// Policy is the task consumer's projection, not the platform configuration.
type Policy struct {
	ActiveTaskLimit int
	Resource        ResourcePolicy
	Timeouts        Timeouts
}
type ResourcePolicy struct {
	StoredFileGB, DailyUploadMB, GeneratedFileMB, StructuredDataMB, TaskDataGB int64
	AssetCount, CanvasCount, TaskCount                                         int64
}
type Timeouts struct {
	AgentStepTimeoutSeconds, DefaultTimeoutMinutes, VideoTimeoutMinutes int
	ImageTimeoutMinutes, AudioTimeoutMinutes, TextTimeoutMinutes        int
}
type StorageUsage struct{ AssetCount, AssetBytes, CanvasCount, CanvasBytes, TaskCount, TaskBytes int64 }

// TaskStore preserves the original atomic task/order/submission mutation. The
// implementation must adapt the callback using that exact transaction.
type TaskStore interface {
	Task(string) (*model.Task, error)
	ActiveTaskCountForUser(string) (int64, error)
	UserStorageUsage(string) (StorageUsage, error)
	UserStoredFileBytes(string) (int64, error)
	DailyUploadBytes(string, string) (int64, error)
	CreateAdmittedTask(*model.Task, *model.BillingOrder, int, TaskCreatedEffect, *model.PlatformSubmission) error
	SaveCompletion(*model.Task, model.TaskStatus, []model.Result, func(CompletionTxPort) error) error
	NextPrefixedID(string) (string, error)
	CreateRouteAttempt(*model.RouteAttempt) error
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelState(string, string) (json.RawMessage, error)
}

// CompletionTxPort binds both project and resource registration to the save
// transaction. It must never reconstruct a partial application Service.
type CompletionTxPort interface {
	FinalizeProjectImage(model.Task, json.RawMessage) (json.RawMessage, error)
	RegisterRecoveredOutputs(model.Task) error
}
type ModelPort interface {
	ResolveTaskLogicalModelRaw(string, string, json.RawMessage, *logicalmodel.PinnedRoute) (json.RawMessage, error)
	ValidateTaskCapabilityRaw(json.RawMessage) (json.RawMessage, error)
	TaskBillingOrderRaw(string, *model.Task, json.RawMessage) (*model.BillingOrder, error)
	BeginTaskRouteAttempt(*model.Task) (*model.RouteAttempt, error)
	MarkRouteAttemptDispatching(*model.RouteAttempt) error
	NextRouteAttemptAfterFailure(*model.Task, *model.RouteAttempt, error) (*model.RouteAttempt, error)
	FinishTaskRouteAttempt(*model.RouteAttempt, *model.Task, error)
	RequireChannelForUser(string, string) error
	NormalizedChannelModelCapabilityRaw(json.RawMessage) (json.RawMessage, error)
}
type StorageLock interface {
	sync.Locker
	TryLock() bool
}
type CreationEffects struct {
	NewID                 func() string
	Draining              func() bool
	Policy                func(context.Context) (Policy, error)
	FeatureEnabled        func(string) (bool, error)
	RequireFeatures       func(string, string, string, string, string, json.RawMessage) error
	RequireCustomChannels func() error
	ModelAccess           func(string) (*logicalmodel.Access, error)
	PrepareWorkbench      func(string, json.RawMessage, string) (string, json.RawMessage, error)
	PrepareEcommerce      func(TaskIntent, json.RawMessage) (json.RawMessage, error)
	PrepareVideo          func(string, json.RawMessage) (string, json.RawMessage, bool, error)
	ResolveMentions       func(string, string, string) error
	RequireWorkflow       func(string, string) error
	EnsureProject         func(string, string) error
	StoredLimit           func(string, int64) (int64, error)
	PendingBytes          func(string) int64
	ProtectSecrets        func(json.RawMessage) (json.RawMessage, error)
	DefaultCreateEffect   func(string, string, json.RawMessage) (TaskCreatedEffect, error)
	DefaultPlatformEffect func(*model.Task) (TaskCreatedEffect, error)
	AdmissionTask         func(string, Admission) *model.Task
	MapCreateError        func(error, int) (error, bool)
	RecordActivity        func(string, string, int)
	Log                   func(string, string, string, string, string) error
	Wake                  func()
	SubmitResolved        func(ResolvedSubmission) (*model.Task, error)
}
type Dependencies struct {
	Store    TaskStore
	Models   ModelPort
	Lock     StorageLock
	Grants   ControlGrantor
	Effects  CreationEffects
	Terminal *taskruntime.TerminalCoordinator
}
type Runtime struct {
	store         TaskStore
	models        ModelPort
	lock          StorageLock
	grants        ControlGrantor
	effects       CreationEffects
	terminal      *taskruntime.TerminalCoordinator
	cancelMu      sync.Mutex
	activeCancels map[string]context.CancelFunc
	worker        *workerRuntime
	lifecycle     *lifecycleRuntime
	cancellation  *cancellationRuntime
}

func NewRuntime(d Dependencies) (*Runtime, error) {
	if replayNil(d.Store) || replayNil(d.Models) || replayNil(d.Lock) || d.Terminal == nil {
		return nil, ErrUnavailable
	}
	if err := d.Effects.validate(); err != nil {
		return nil, err
	}
	return &Runtime{store: d.Store, models: d.Models, lock: d.Lock, grants: d.Grants, effects: d.Effects, terminal: d.Terminal, activeCancels: make(map[string]context.CancelFunc)}, nil
}

// Validate the complete creation effect contract before publishing the runtime.
// Grants remain optional until a caller requests a controlled submission.
func (e CreationEffects) validate() error {
	for _, effect := range []any{
		e.NewID, e.Draining, e.Policy, e.FeatureEnabled, e.RequireFeatures, e.RequireCustomChannels, e.ModelAccess,
		e.PrepareWorkbench, e.PrepareEcommerce, e.PrepareVideo, e.ResolveMentions, e.RequireWorkflow, e.EnsureProject,
		e.StoredLimit, e.PendingBytes, e.ProtectSecrets, e.DefaultCreateEffect, e.DefaultPlatformEffect,
		e.AdmissionTask, e.MapCreateError, e.RecordActivity, e.Log, e.Wake, e.SubmitResolved,
	} {
		if replayNil(effect) {
			return ErrUnavailable
		}
	}
	return nil
}

// Completion and all terminal actions share one configured coordinator.
func (r *Runtime) MarkPreparationFailure(t *model.Task, stage string, e error, uncertain bool, refund string) error {
	return r.terminal.MarkPreparationFailure(t, stage, e, uncertain, refund)
}
func (r *Runtime) HandleExecutionFailure(t *model.Task, e error, succeeded, slotFailed bool) error {
	return r.terminal.HandleExecutionFailure(t, e, succeeded, slotFailed)
}
func (r *Runtime) HandleCancelledResult(t model.Task) error {
	return r.terminal.HandleCancelledResult(t)
}
func (r *Runtime) HandleResultPersistenceFailure(t *model.Task, e error) (bool, error) {
	return r.terminal.HandleResultPersistenceFailure(t, e)
}
func (r *Runtime) HandleSuccess(t *model.Task) error { return r.terminal.HandleSuccess(t) }
func (r *Runtime) HandleSuccessWithSettlement(t *model.Task, settle func() error) error {
	return r.terminal.HandleSuccessWithSettlement(t, settle)
}
func (r *Runtime) HandleAlreadyCancelled(t model.Task) error {
	return r.terminal.HandleAlreadyCancelled(t)
}

func (r *Runtime) RegisterActiveTask(id string, cancel context.CancelFunc) {
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
	r.activeCancels[id] = cancel
}
func (r *Runtime) UnregisterActiveTask(id string) {
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
	delete(r.activeCancels, id)
}
func (r *Runtime) CancelActiveTask(id string) {
	r.cancelMu.Lock()
	cancel := r.activeCancels[id]
	r.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}
func LeaseRenewContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
}
