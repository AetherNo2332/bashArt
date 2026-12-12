package bootstrap

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	workflowtools "yingce/backend/internal/tools/workflow"
)

type legacyFixtureTaskDelivery struct{}

func (legacyFixtureTaskDelivery) TaskForExecution(context.Context, taskmod.ExecutionLease) (taskmod.ExecutionTask, error) {
	return taskmod.ExecutionTask{}, taskmod.ErrLeaseNotHeld
}

func (legacyFixtureTaskDelivery) Route(context.Context, taskmod.ExecutionLease, taskmod.ResultEnvelope) error {
	return taskmod.ErrSinkRouterUnavailable
}

type legacyFixtureStep16TaskWorkerStore struct{ *repository.Repository }

func (s legacyFixtureStep16TaskWorkerStore) ClaimNextTask(ctx context.Context, owner string, d time.Duration) (*model.Task, error) {
	return s.Repository.WithContext(ctx).ClaimNextTask(owner, d)
}
func (s legacyFixtureStep16TaskWorkerStore) RenewTaskLease(ctx context.Context, id, owner string, d time.Duration) error {
	return s.Repository.WithContext(ctx).RenewTaskLease(id, owner, d)
}

type legacyFixtureStep16WorkerHost struct {
	svc          *Host
	generation   func() *step16TaskFixtureGeneration
	agent        func(*model.Task) bool
	agentMessage string
}

func (h legacyFixtureStep16WorkerHost) RunLoop(run func(context.Context)) bool {
	return h.svc.Process.Worker().GoLoop(run)
}
func (h legacyFixtureStep16WorkerHost) RunTask(run func()) bool {
	return h.svc.Process.Worker().GoTask(run)
}
func (h legacyFixtureStep16WorkerHost) AcquireSlot(ctx context.Context, limit int) (taskapp.WorkerLease, bool, error) {
	v, ok, e := h.svc.PlatformCoordinator().AcquireLease(ctx, "workers", limit, time.Minute)
	if e != nil || !ok {
		return nil, ok, e
	}
	return v, ok, nil
}
func (h legacyFixtureStep16WorkerHost) Concurrency() (int, error) {
	s, e := h.svc.Platform().RuntimeConcurrencySetting()
	return s.WorkerConcurrency, e
}
func (h legacyFixtureStep16WorkerHost) Wake() { h.svc.WakeTaskDispatcher() }
func (h legacyFixtureStep16WorkerHost) WakeChannel() <-chan struct{} {
	return h.svc.TaskDispatcherWake()
}
func (h legacyFixtureStep16WorkerHost) WorkerID() string { return h.svc.ResourceWorkerID() }
func (h legacyFixtureStep16WorkerHost) ExecutionContext(ctx context.Context, t model.Task) context.Context {
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	ctx = h.generation().WithTask(ctx, t)
	if metadata.SubmissionKey != "" {
		next, _, _ := generation.ExecutionFromContext(ctx)
		next.SubmissionKey = metadata.SubmissionKey
		ctx = generation.WithExecutionMetadata(ctx, next)
	}
	return ctx
}
func (h legacyFixtureStep16WorkerHost) AgentOperation(t *model.Task) bool {
	return h.agent != nil && h.agent(t)
}
func (h legacyFixtureStep16WorkerHost) AgentTimeoutMessage() string { return h.agentMessage }
func (h legacyFixtureStep16WorkerHost) ChannelSlotFailure(e error) bool {
	code, _ := platform.ChannelSlotFailureDetails(e)
	return code != ""
}

type legacyFixtureStep16TaskWorkerOptions struct {
	Repository          *repository.Repository
	Service             *Host
	Runtime             *taskapp.Runtime
	Generation          func() *step16TaskFixtureGeneration
	Media               func() *taskapp.MediaRuntime
	Timeline            func(context.Context, *model.Task) error
	Replay              func() *taskapp.ReplayService
	AgentOperation      func(*model.Task) bool
	AgentTimeoutMessage string
	ProcessGeneration   func(context.Context, model.Task) (json.RawMessage, json.RawMessage, error)
	Delivery            taskmod.WorkerDelivery
}

func legacyFixtureConfigureStep16TaskWorker(o legacyFixtureStep16TaskWorkerOptions) error {
	s, r := o.Service, o.Runtime
	if s == nil || r == nil || o.Repository == nil || o.Generation == nil || o.Media == nil || o.Timeline == nil || o.Replay == nil || o.Delivery == nil {
		return taskapp.ErrUnavailable
	}
	effects := taskapp.ExecutionEffects{DecryptInput: s.DecryptTaskInputJSON,
		ProcessGeneration: func(ctx context.Context, t model.Task) (json.RawMessage, json.RawMessage, error) {
			if o.ProcessGeneration != nil {
				return o.ProcessGeneration(ctx, t)
			}
			if o.Generation() == nil {
				return nil, nil, taskapp.ErrUnavailable
			}
			var input generation.Input
			if err := legacyFixtureDecodeStep16TaskWire(json.RawMessage(t.InputJSON), &input); err != nil {
				return nil, nil, err
			}
			resolved, err := o.Generation().ResolveConfig(input.Config)
			if err != nil {
				return nil, nil, err
			}
			input.Config = resolved
			v, e := o.Generation().Engine().Execute(ctx, generation.ExecuteRequest{UserID: t.UserID, ProjectID: t.ProjectID, TaskType: t.Type, FallbackPrompt: t.Prompt, ParsedInput: &input})
			if e != nil {
				return nil, nil, e
			}
			raw, e := json.Marshal(v)
			return raw, nil, e
		},
		Timeline: o.Timeline, ResumeMedia: func(ctx context.Context, t *model.Task) (json.RawMessage, error) {
			if o.Media() == nil || o.Generation() == nil || t == nil {
				return nil, taskapp.ErrMediaUnavailable
			}
			ctx = o.Generation().WithTask(ctx, *t)
			return o.Media().ResumeTaskMediaRaw(ctx, t)
		},
		FinishMedia: func(t *model.Task, raw json.RawMessage, e error) error {
			if o.Media() == nil {
				return taskapp.ErrMediaUnavailable
			}
			return o.Media().FinishTaskMediaRecovery(t, raw, e)
		},
		PersistResourceResult: func(user string, raw json.RawMessage) (json.RawMessage, error) {
			return s.ResourceService.PersistGeneratedMediaResultRaw(user, raw, false)
		},
		FinalizeCharacter: func(t *model.Task, raw json.RawMessage) error {
			_, e := s.ProjectRuntime.FinalizeCharacterTurnaroundTask(*t, raw)
			return e
		}, MarkBillingRunning: s.TaskBillingRuntime().MarkBillingRunning, BillingReview: s.TaskBillingRuntime().BillingFailureRequiresReview,
		ProtocolFacts: func(id string) (taskapp.ProtocolFacts, bool) {
			adapter, ok := generationEngineForContext(context.Background()).ProtocolRegistry().Get(id)
			if !ok {
				return taskapp.ProtocolFacts{}, false
			}
			m := adapter.Metadata()
			return taskapp.ProtocolFacts{DetachedPolling: m.DetachedPolling, Poll: m.Poll, Execution: m.Execution}, true
		},
		ResolveConfig: func(v generation.Config) (generation.Config, error) {
			if o.Generation() == nil {
				return generation.Config{}, taskapp.ErrUnavailable
			}
			return o.Generation().ResolveConfig(v)
		},
		WakeAfterTask: func(id, raw string) {
			if s.DramaApplication != nil {
				s.DramaApplication.WakeAfterTask(id, raw)
			}
		},
	}
	if err := r.ConfigureWorker(taskapp.WorkerDependencies{Store: legacyFixtureStep16TaskWorkerStore{o.Repository}, Host: legacyFixtureStep16WorkerHost{s, o.Generation, o.AgentOperation, o.AgentTimeoutMessage}, Delivery: o.Delivery, Effects: effects, MaxSlots: platform.MaxChannelConcurrencyLimit}); err != nil {
		return err
	}
	return r.ConfigureLifecycle(legacyFixtureStep16TaskLifecycle{repo: o.Repository, svc: s, runtime: r, Replay: o.Replay})
}
func legacyFixtureIsStep16Workflow(id string) bool { return workflowtools.IsRunningHubInterface(id) }
