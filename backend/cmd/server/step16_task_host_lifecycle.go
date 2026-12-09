package main

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type step16TaskLifecycle struct {
	repo    *repository.Repository
	svc     *service.Service
	runtime *taskapp.Runtime
	Replay  func() *taskapp.ReplayService
}

func (h step16TaskLifecycle) Retry(user, id string) (*model.Task, error) {
	return taskmod.NewRetryer(h.repo, step16RetryHost{h}).Retry(user, id)
}
func (h step16TaskLifecycle) Cancel(ctx context.Context, user, id string, intent model.TaskCancellationIntent) (*model.Task, error) {
	return taskmod.NewCanceller(h.repo, step16CancelHost{h}).Cancel(ctx, user, id, intent)
}
func (h step16TaskLifecycle) Query(ctx context.Context, user, id string) (*model.Task, error) {
	return taskmod.New(h.repo).Query(ctx, user, id)
}
func (h step16TaskLifecycle) List(ctx context.Context, user string, o taskapp.TaskListOptions) ([]taskmod.Summary, error) {
	page, err := taskmod.New(h.repo).List(ctx, user, taskmod.ListFilter{Limit: o.Limit, ProjectID: o.ProjectID, ActiveOnly: o.ActiveOnly, WorkbenchKind: o.WorkbenchKind})
	if err != nil {
		return nil, err
	}
	return taskmod.SummariesWithBilling(page.Tasks, page.Orders), nil
}
func (h step16TaskLifecycle) TaskLogs(user, id string) ([]model.TaskLog, error) {
	return h.repo.TaskLogs(user, id)
}
func (h step16TaskLifecycle) HydrateProviderRequestID(t *model.Task) {
	taskmod.HydrateProviderRequestID(h.repo, t)
}

type step16RetryHost struct{ step16TaskLifecycle }

func (h step16RetryHost) Draining() bool { return h.svc.IsDraining() }
func (h step16RetryHost) DecryptInput(raw string) (string, error) {
	return h.svc.DecryptTaskInputJSON(raw)
}
func (h step16RetryHost) RequireTaskFeatures(u, p, t, o, w string, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	return h.svc.RequireTaskGenerationFeaturesRaw(u, p, t, o, w, raw)
}
func (h step16RetryHost) PrepareLogicalRetry(t *model.Task, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	raw, retryErr := h.svc.ModelRuntime.PrepareLogicalTaskRetryRaw(t, raw)
	if len(raw) > 0 {
		var next map[string]any
		if e := decodeStep16TaskWire(raw, &next); e != nil {
			return e
		}
		clear(input)
		for k, v := range next {
			input[k] = v
		}
	}
	return retryErr
}
func (h step16RetryHost) RequireCustomChannels(input map[string]any) error {
	config, _ := input["config"].(map[string]any)
	channel, _ := config["channelId"].(string)
	base, _ := config["baseUrl"].(string)
	key, _ := config["apiKey"].(string)
	protocolID, _ := config["interfaceType"].(string)
	if isStep16Workflow(protocolID) || channel != "" || generation.SystemChannelIDFromBaseURL(base) != "" || base == "" || key == "" {
		return nil
	}
	return h.svc.Platform().RequireFeature(platform.FeatureCustomChannels)
}
func (h step16RetryHost) CappedRetryBillingOrder(user string, t *model.Task, input map[string]any) (*model.BillingOrder, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return nil, e
	}
	order, e := h.svc.ModelRuntime.TaskBillingOrderRaw(user, t, raw)
	if e != nil {
		return nil, e
	}
	if h.svc.CreationGeneration == nil {
		return nil, taskapp.ErrUnavailable
	}
	return order, h.svc.CreationGeneration.ApplyRetryCap(user, t, order)
}
func (h step16RetryHost) ActiveTaskLimit() (int, error) {
	p, e := h.svc.Platform().RuntimePolicy()
	return p.Task.ActiveTaskLimit, e
}
func (h step16RetryHost) EnsureProjectActive(u, p string) error {
	return h.svc.ProjectRuntime.EnsureTaskProjectActive(u, p)
}
func (h step16RetryHost) CheckRetryEligibility(id string) error {
	return h.svc.TaskBillingRuntime().CheckRetryEligibility(id)
}
func (h step16RetryHost) Log(u, t, l, m, p string) error { return h.svc.ProjectLog(u, t, l, m, p) }

type step16CancelHost struct{ step16TaskLifecycle }

func (h step16CancelHost) CancelActiveTask(id string) { h.runtime.CancelActiveTask(id) }
func (h step16CancelHost) FinalizeTextReplay(id string, status model.TaskStatus) error {
	if h.Replay == nil || h.Replay() == nil {
		return taskapp.ErrReplayUnavailable
	}
	return h.Replay().FinalizeTaskTextReplay(id, status)
}
func (h step16CancelHost) Log(u, t, l, m, p string) error { return h.svc.ProjectLog(u, t, l, m, p) }
func (h step16CancelHost) RunWorkerTask(run func()) bool  { return h.svc.WorkerRuntime().GoTask(run) }
func (h step16CancelHost) RequestProviderCancellation(ctx context.Context, t *model.Task) error {
	return h.runtime.RequestProviderCancellation(ctx, t)
}
func (h step16CancelHost) RefundBilling(id, reason string) error {
	return h.svc.TaskBillingRuntime().RefundBilling(id, reason)
}
func (h step16CancelHost) MarkBillingUncertain(id, reason string) error {
	return h.svc.TaskBillingRuntime().MarkBillingUncertain(id, reason)
}
