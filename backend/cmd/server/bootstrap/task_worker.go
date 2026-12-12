package bootstrap

import (
	"context"
	"encoding/json"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskworker "yingce/backend/internal/taskadapters/worker"
)

type taskWorkerOptions struct {
	Repository          *repository.Repository
	Service             *Host
	Runtime             *taskapp.Runtime
	Generation          func() *generationRuntime
	Media               func() *taskapp.MediaRuntime
	Timeline            func(context.Context, *model.Task) error
	Replay              func() *taskapp.ReplayService
	AgentOperation      func(*model.Task) bool
	AgentTimeoutMessage string
	Delivery            taskmod.WorkerDelivery
}

func configureTaskWorker(o taskWorkerOptions) error {
	s, r := o.Service, o.Runtime
	if s == nil || r == nil || o.Repository == nil || o.Generation == nil || o.Media == nil || o.Timeline == nil || o.Replay == nil || o.Delivery == nil {
		return taskapp.ErrUnavailable
	}
	effects := taskapp.ExecutionEffects{DecryptInput: s.DecryptTaskInputJSON,
		ProcessGeneration: func(ctx context.Context, t model.Task) (json.RawMessage, json.RawMessage, error) {
			if o.Generation() == nil {
				return nil, nil, taskapp.ErrUnavailable
			}
			v, e := o.Generation().Engine().Execute(ctx, generation.ExecuteRequest{UserID: t.UserID, ProjectID: t.ProjectID, TaskType: t.Type, FallbackPrompt: t.Prompt, RawInput: t.InputJSON})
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
			// Checkpoint resume bypasses normal generation execution. Restore the
			// same task context for download proxy routing and request observation.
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
			adapter, ok := s.PluginApplication.ProtocolRegistry().Get(id)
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
	host, err := taskworker.NewHost(taskworker.HostOptions{
		RunLoop: func(run func(context.Context)) bool { return s.Process.Worker().GoLoop(run) },
		RunTask: func(run func()) bool { return s.Process.Worker().GoTask(run) },
		AcquireSlot: func(ctx context.Context, limit int) (taskapp.WorkerLease, bool, error) {
			v, ok, e := s.PlatformCoordinator().AcquireLease(ctx, "workers", limit, time.Minute)
			if e != nil || !ok {
				return nil, ok, e
			}
			return v, ok, nil
		},
		Concurrency: func() (int, error) {
			p, e := s.Platform().RuntimeConcurrencySetting()
			return p.WorkerConcurrency, e
		},
		Wake:                s.WakeTaskDispatcher,
		WakeChannel:         s.TaskDispatcherWake,
		WorkerID:            s.Process.Identity,
		WithTask:            func(ctx context.Context, t model.Task) context.Context { return o.Generation().WithTask(ctx, t) },
		AgentOperation:      o.AgentOperation,
		AgentTimeoutMessage: o.AgentTimeoutMessage,
		ChannelSlotFailure: func(e error) bool {
			code, _ := platform.ChannelSlotFailureDetails(e)
			return code != ""
		},
	})
	if err != nil {
		return err
	}
	if err := r.ConfigureWorker(taskapp.WorkerDependencies{Store: taskstore.NewWorkerStore(o.Repository), Host: host, Delivery: o.Delivery, Effects: effects, MaxSlots: platform.MaxChannelConcurrencyLimit}); err != nil {
		return err
	}
	lifecycle, err := composeTaskLifecycle(o.Repository, s, r, o.Replay)
	if err != nil {
		return err
	}
	return r.ConfigureLifecycle(lifecycle)
}
