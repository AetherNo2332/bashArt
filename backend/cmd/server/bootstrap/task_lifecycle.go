package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
	lifecycleadapter "yingce/backend/internal/taskadapters/lifecycle"
)

// composeTaskLifecycle binds the task lifecycle port to the single repository
// and to explicit retry/cancel capability adapters. The adapters own wire
// adaptation; the composition root only selects the Host capabilities. It is a
// function value so this adapter does not add another persistence-typed
// declaration to the bootstrap package.
var composeTaskLifecycle = func(repo *repository.Repository, s *Host, runtime *taskapp.Runtime, replay func() *taskapp.ReplayService) (taskapp.LifecyclePort, error) {
	if repo == nil || s == nil || runtime == nil || replay == nil {
		return nil, taskapp.ErrUnavailable
	}
	retry := lifecycleadapter.NewRetryHost(lifecycleadapter.RetryOptions{
		Draining:     s.Process.IsDraining,
		DecryptInput: s.DecryptTaskInputJSON,
		RequireTaskFeatures: func(u, p, t, o, w string, raw json.RawMessage) error {
			return s.RequireTaskGenerationFeaturesRaw(u, p, t, o, w, raw)
		},
		PrepareLogicalRetry: func(t *model.Task, raw json.RawMessage) (json.RawMessage, error) {
			return s.ModelRuntime.PrepareLogicalTaskRetryRaw(t, raw)
		},
		RequireCustomChannels: func() error { return s.Platform().RequireFeature(platform.FeatureCustomChannels) },
		RetryBillingOrder: func(u string, t *model.Task, raw json.RawMessage) (*model.BillingOrder, error) {
			return s.ModelRuntime.TaskBillingOrderRaw(u, t, raw)
		},
		ApplyRetryCap: func(u string, t *model.Task, order *model.BillingOrder) error {
			if s.CreationGeneration == nil {
				return taskapp.ErrUnavailable
			}
			return s.CreationGeneration.ApplyRetryCap(u, t, order)
		},
		ActiveTaskLimit: func() (int, error) {
			p, e := s.Platform().RuntimePolicy()
			return p.Task.ActiveTaskLimit, e
		},
		EnsureProjectActive: func(u, p string) error { return s.ProjectRuntime.EnsureTaskProjectActive(u, p) },
		CheckRetryEligibility: func(id string) error {
			return s.TaskBillingRuntime().CheckRetryEligibility(id)
		},
		Log: s.ProjectLog,
	})
	cancel := lifecycleadapter.NewCancelHost(lifecycleadapter.CancelOptions{
		CancelActiveTask:            runtime.CancelActiveTask,
		Replay:                      replay,
		Log:                         s.ProjectLog,
		RunTask:                     func(run func()) bool { return s.Process.Worker().GoTask(run) },
		RequestProviderCancellation: runtime.RequestProviderCancellation,
		RefundBilling: func(id, reason string) error {
			return s.TaskBillingRuntime().RefundBilling(id, reason)
		},
		MarkBillingUncertain: func(id, reason string) error {
			return s.TaskBillingRuntime().MarkBillingUncertain(id, reason)
		},
	})
	return taskstore.NewLifecycle(repo, retry, cancel)
}
