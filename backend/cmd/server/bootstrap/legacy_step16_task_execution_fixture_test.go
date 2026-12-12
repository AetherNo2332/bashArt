package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	timelineapp "yingce/backend/internal/timeline/application"
)

// Only test vocabulary lives here. Claims, fencing and finishing all execute
// through the configured production task owner.
type taskWorkerCoordinator struct{ service *Host }

func newTaskWorkerCoordinator(s *Host) *taskWorkerCoordinator {
	return &taskWorkerCoordinator{service: s}
}
func (s *Host) taskWorker() *taskWorkerCoordinator { return newTaskWorkerCoordinator(s) }
func (w *taskWorkerCoordinator) claimNextTask(ctx context.Context, owner string) (taskmod.ClaimedWorkerTask, error) {
	return w.service.TaskApplication.ClaimWorkerTask(ctx, owner)
}
func (w *taskWorkerCoordinator) processClaimedTask(t *model.Task, slot taskapp.WorkerLease) error {
	return w.service.TaskApplication.ProcessClaimedTask(taskmod.ClaimedWorkerTask{Task: t}, slot)
}
func (s *Host) processTask(ctx context.Context, t model.Task) (map[string]interface{}, []map[string]interface{}, error) {
	raw, ops, err := s.TaskApplication.ProcessTask(ctx, t)
	var result map[string]interface{}
	var canvas []map[string]interface{}
	if err == nil && len(raw) > 0 {
		err = json.Unmarshal(raw, &result)
	}
	if err == nil && len(ops) > 0 {
		err = json.Unmarshal(ops, &canvas)
	}
	return result, canvas, err
}

type step16TaskFixtureGeneration struct{ svc *Host }

func (h *step16TaskFixtureGeneration) Engine() *generation.Engine {
	if h != nil && h.svc != nil {
		if engine := h.svc.GenerationEngine(); engine != nil {
			return engine
		}
	}
	return standaloneGenerationEngine()
}
func (h *step16TaskFixtureGeneration) ResolveConfig(c generation.Config) (generation.Config, error) {
	return h.svc.resolveProviderConfig(c)
}
func (h *step16TaskFixtureGeneration) WithTask(ctx context.Context, t model.Task) context.Context {
	return withProviderAnalytics(ctx, h.svc, t)
}

func step16TaskFixtureWorkerOptions(s *Host) legacyFixtureStep16TaskWorkerOptions {
	return legacyFixtureStep16TaskWorkerOptions{Repository: s.repo, Service: s, Runtime: s.TaskApplication,
		Generation: func() *step16TaskFixtureGeneration { return &step16TaskFixtureGeneration{s} },
		Media:      func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }, Replay: func() *taskapp.ReplayService { return s.TextReplayApplication },
		Timeline: func(ctx context.Context, t *model.Task) error {
			if s.TimelineApplication == nil {
				return taskapp.ErrUnavailable
			}
			var err error
			switch t.Type {
			case model.TaskTypeTimelineTranscription:
				err = s.TimelineApplication.ProcessTimelineTranscription(t, ctx)
			case model.TaskTypeTimelineRender:
				err = s.TimelineApplication.ProcessTimelineRender(t, ctx)
			default:
				return taskapp.ErrUnavailable
			}
			if errors.Is(err, timelineapp.ErrTaskStateConflict) {
				return errors.Join(taskapp.ErrExecutionStateConflict, err)
			}
			return err
		}, AgentOperation: func(t *model.Task) bool { return taskmod.HasAgentOrigin(t.InputJSON) }, AgentTimeoutMessage: "Agent 单步执行超时", Delivery: legacyFixtureTaskDelivery{}}
}

func step16CommitFixtureTransaction(repo *repository.Repository, t *model.Task, o *model.BillingOrder, p platform.RuntimePolicySetting, hook repository.TaskCreateHook, records ...*model.PlatformSubmission) error {
	if repo == nil {
		return taskapp.ErrUnavailable
	}
	var record *model.PlatformSubmission
	if len(records) > 0 {
		record = records[0]
	}
	return taskapp.CommitTransactionTask(step16TaskFixtureTransaction{step16TimelineTaskStore: step16TimelineTaskStore{Repository: repo}, records: records}, t, o, legacyFixtureStep16TaskPolicy(p), step16TimelineTaskEffect(hook), record)
}

type step16TaskFixtureTransaction struct {
	step16TimelineTaskStore
	records []*model.PlatformSubmission
}

func (s step16TaskFixtureTransaction) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, _ *model.PlatformSubmission) error {
	var hook repository.TaskCreateHook
	if effect != nil {
		hook = func(tx *repository.Repository, t *model.Task) error {
			return effect(context.Background(), step16TimelineTaskTx{tx}, t)
		}
	}
	if o != nil {
		return s.Repository.CreateTaskWithCreditReservationAndHook(t, o, limit, hook, s.records...)
	}
	return s.Repository.CreateTaskWithActiveLimitAndHook(t, limit, hook, s.records...)
}
