package main

import (
	"context"
	"errors"
	"log"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	timelineapp "yingce/backend/internal/timeline/application"
)

// Foundation and execution must already be installed. This factory constructs
// one task authority and registers its loops without starting the shared worker.
type step16TaskBootstrapOptions struct {
	Repository          *repository.Repository
	Service             *service.Service
	Generation          func() *step16GenerationRuntime
	AgentOperation      func(*model.Task) bool
	AgentTimeoutMessage string
}
type step16TaskGrants struct{ svc *service.Service }

func (h step16TaskGrants) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h step16TaskGrants) GrantForTarget(ctx context.Context, p identity.Principal, t taskmod.TargetRef) (identity.Grant, error) {
	return h.svc.GrantTaskTarget(ctx, p, t)
}

func prepareStep16TaskRuntime(o step16TaskBootstrapOptions) error {
	if err := validateStep16TaskBootstrap(o); err != nil {
		return err
	}
	s, repo := o.Service, o.Repository
	media := func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }
	replay := func() *taskapp.ReplayService { return s.TextReplayApplication }
	terminal, err := newStep16TaskTerminal(step16TaskTerminalOptions{Repository: repo, Service: s, Replay: replay, Media: media, Metadata: o.Generation().Metadata})
	if err != nil {
		return err
	}
	core, err := newStep16TaskCore(step16TaskCoreOptions{Service: s, Repository: repo, Media: media, Terminal: terminal, Grants: step16TaskGrants{s}, Wake: s.WakeTaskDispatcher})
	if err != nil {
		return err
	}
	timeline, err := newStep16TimelineRuntime(repo, s, core)
	if err != nil {
		return err
	}
	runTimeline := func(ctx context.Context, t *model.Task) error {
		if t == nil {
			return taskapp.ErrUnavailable
		}
		switch t.Type {
		case model.TaskTypeTimelineTranscription:
			return step16TimelineExecutionError(timeline.ProcessTimelineTranscription(t, ctx))
		case model.TaskTypeTimelineRender:
			return step16TimelineExecutionError(timeline.ProcessTimelineRender(t, ctx))
		}
		return taskapp.ErrUnavailable
	}
	if err := configureStep16TaskWorker(step16TaskWorkerOptions{Repository: repo, Service: s, Runtime: core, Generation: o.Generation, Media: media, Timeline: runTimeline, Replay: replay, AgentOperation: o.AgentOperation, AgentTimeoutMessage: o.AgentTimeoutMessage}); err != nil {
		return err
	}
	if err := configureStep16TaskCancellation(step16TaskCancellationOptions{Repository: repo, Service: s, Runtime: core, Generation: o.Generation}); err != nil {
		return err
	}
	// Publish only after the full graph is valid. All late media/creation lookups
	// resolve this same core; the caller's configured repository is never replaced.
	s.TaskApplication = core
	s.TimelineApplication = timeline
	s.TaskHookAdapter = step16TaskEffect
	s.CommitTransactionTask = step16CommitTransactionTask
	// Service.StartWorker invokes starters only after Worker.Start succeeds.
	// Run them again after Stop/Start; a lifetime once would strand both loops.
	s.AddDomainWorkerStarters(func() {
		if err := core.Start(context.Background()); err != nil {
			log.Printf("task worker start failed: %v", err)
		}
		if err := core.StartProviderCancellation(context.Background()); err != nil {
			log.Printf("task cancellation worker start failed: %v", err)
		}
	})
	return nil
}

func step16TimelineExecutionError(err error) error {
	if errors.Is(err, timelineapp.ErrTaskStateConflict) {
		return errors.Join(taskapp.ErrExecutionStateConflict, err)
	}
	return err
}
func validateStep16TaskBootstrap(o step16TaskBootstrapOptions) error {
	if o.Repository == nil || o.Service == nil || o.Generation == nil || o.Generation() == nil {
		return taskapp.ErrUnavailable
	}
	s := o.Service
	if s.TaskApplication != nil || s.TimelineApplication != nil {
		return taskapp.ErrUnavailable
	}
	if s.TaskMediaRuntime == nil || s.TextReplayApplication == nil || s.PluginApplication == nil || s.ResourceService == nil {
		return taskapp.ErrUnavailable
	}
	if o.AgentOperation == nil || o.AgentTimeoutMessage == "" {
		return taskapp.ErrUnavailable
	}
	return nil
}
