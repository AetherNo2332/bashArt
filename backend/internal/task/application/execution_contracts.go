package application

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

type WorkerStore interface {
	taskmod.WorkerBindingRepository
	ClaimNextTask(context.Context, string, time.Duration) (*model.Task, error)
	RenewTaskLease(context.Context, string, string, time.Duration) error
	ReleaseTaskLease(string, string) error
	UpdateTaskProgressForLease(string, string, string, int) error
	RouteAttempts(string, int) ([]model.RouteAttempt, error)
	DeferRunningTaskForProviderPoll(string, string, string, time.Duration) error
}
type WorkerLease interface {
	Token() string
	Renew(context.Context) error
	Release()
}
type WorkerHost interface {
	RunLoop(func(context.Context)) bool
	RunTask(func()) bool
	AcquireSlot(context.Context, int) (WorkerLease, bool, error)
	Concurrency() (int, error)
	Wake()
	WakeChannel() <-chan struct{}
	WorkerID() string
	ExecutionContext(context.Context, model.Task) context.Context
	AgentOperation(*model.Task) bool
	AgentTimeoutMessage() string
	ChannelSlotFailure(error) bool
}
type ExecutionEffects struct {
	DecryptInput          func(string) (string, error)
	ProcessGeneration     func(context.Context, model.Task) (json.RawMessage, json.RawMessage, error)
	Timeline              func(context.Context, *model.Task) error
	ResumeMedia           func(context.Context, *model.Task) (json.RawMessage, error)
	FinishMedia           func(*model.Task, json.RawMessage, error) error
	PersistResourceResult func(string, json.RawMessage) (json.RawMessage, error)
	FinalizeCharacter     func(*model.Task, json.RawMessage) error
	MarkBillingRunning    func(string) error
	BillingReview         func(string, string, error) bool
	ProtocolFacts         func(string) (ProtocolFacts, bool)
	ResolveConfig         func(generation.Config) (generation.Config, error)
	WakeAfterTask         func(string, string)
}
type ProtocolFacts struct {
	DetachedPolling bool
	Poll, Execution string
}
type WorkerDependencies struct {
	Store    WorkerStore
	Host     WorkerHost
	Delivery taskmod.WorkerDelivery
	Effects  ExecutionEffects
	MaxSlots int
}
type RouteResult struct {
	Result, CanvasOps json.RawMessage
	Err               error
	ProviderSucceeded bool
}
type workerRuntime struct {
	runtime  *Runtime
	store    WorkerStore
	host     WorkerHost
	delivery taskmod.WorkerDelivery
	effects  ExecutionEffects
	maxSlots int
}

func (r *Runtime) ConfigureWorker(d WorkerDependencies) error {
	if r == nil || replayNil(d.Store) || replayNil(d.Host) || d.MaxSlots <= 0 {
		return ErrUnavailable
	}
	e := d.Effects
	for _, v := range []any{e.DecryptInput, e.ProcessGeneration, e.Timeline, e.ResumeMedia, e.FinishMedia, e.PersistResourceResult, e.FinalizeCharacter, e.MarkBillingRunning, e.BillingReview, e.ProtocolFacts, e.ResolveConfig, e.WakeAfterTask} {
		if replayNil(v) {
			return ErrUnavailable
		}
	}
	r.worker = &workerRuntime{runtime: r, store: d.Store, host: d.Host, delivery: d.Delivery, effects: e, maxSlots: d.MaxSlots}
	return nil
}
func (r *Runtime) Start(ctx context.Context) error {
	if r == nil || r.worker == nil {
		return ErrUnavailable
	}
	if !r.worker.host.RunLoop(func(workerCtx context.Context) { r.worker.start(workerCtx) }) {
		return ErrUnavailable
	}
	return nil
}
func (r *Runtime) WakeTaskDispatcher() {
	if r != nil && r.effects.Wake != nil {
		r.effects.Wake()
	}
}
func (r *Runtime) ProcessTask(ctx context.Context, t model.Task) (json.RawMessage, json.RawMessage, error) {
	if r == nil || r.worker == nil {
		return nil, nil, ErrUnavailable
	}
	return r.worker.processTask(ctx, t)
}

// ClaimWorkerTask and ProcessClaimedTask allow a host to drive the same fenced
// delivery path as the dispatcher, without maintaining a second task worker.
func (r *Runtime) ClaimWorkerTask(ctx context.Context, owner string) (taskmod.ClaimedWorkerTask, error) {
	if r == nil || r.worker == nil || ctx == nil {
		return taskmod.ClaimedWorkerTask{}, ErrUnavailable
	}
	return r.worker.claim(ctx, owner)
}

func (r *Runtime) ProcessClaimedTask(claim taskmod.ClaimedWorkerTask, slot WorkerLease) error {
	if r == nil || r.worker == nil || claim.Task == nil {
		return ErrUnavailable
	}
	return r.worker.processClaimedTask(claim.Task, slot, r.worker.finisher(claim))
}
