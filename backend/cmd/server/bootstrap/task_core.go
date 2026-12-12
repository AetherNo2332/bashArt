package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/agent/queue"
	creationadapter "yingce/backend/internal/creationplatform/adapters"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
	"yingce/backend/internal/tools"
)

type taskCoreOptions struct {
	Service    *Host
	Repository *repository.Repository
	Media      func() *taskapp.MediaRuntime
	Terminal   *taskruntime.TerminalCoordinator
	Grants     taskapp.ControlGrantor
	Wake       func()
}

func newTaskCore(o taskCoreOptions) (*taskapp.Runtime, error) {
	s, repo := o.Service, o.Repository
	if s == nil || repo == nil || s.ModelRuntime == nil || s.VideoProcessingRuntime == nil || s.ProjectRuntime == nil || s.EcommerceAgentRuntime == nil || s.AnalyticsApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	locker, ok := s.ResourceStorageLocker().(taskapp.StorageLock)
	if !ok || locker == nil {
		return nil, taskapp.ErrUnavailable
	}
	e := taskapp.CreationEffects{NewID: kernel.NewID, Draining: s.Process.IsDraining,
		Policy: func(ctx context.Context) (taskapp.Policy, error) {
			p, e := platform.New(repo.WithContext(ctx), s.PlatformCoordinator(), nil).RuntimePolicy()
			return taskstore.PolicyFromRuntime(p), e
		},
		FeatureEnabled: s.Platform().FeatureEnabled, RequireFeatures: s.RequireTaskGenerationFeaturesRaw,
		ModelAccess:           s.ModelUserAccess,
		RequireCustomChannels: func() error { return s.Platform().RequireFeature(platform.FeatureCustomChannels) },
		PrepareWorkbench:      s.PrepareWorkbenchTask, PrepareEcommerce: func(intent taskapp.TaskIntent, raw json.RawMessage) (json.RawMessage, error) {
			if s.EcommerceCreativeApplication == nil {
				return nil, taskapp.ErrUnavailable
			}
			return s.EcommerceCreativeApplication.PrepareTaskInput(intent.LogicalModelID, raw, decodeTaskWire)
		},
		PrepareVideo: func(user string, raw json.RawMessage) (string, json.RawMessage, bool, error) {
			v, e := s.VideoProcessingRuntime.PrepareRaw(user, raw)
			return v.Prompt, v.Input, v.Handled, e
		},
		ResolveMentions: func(user, mode, prompt string) error {
			_, e := tools.New(repo, repo).ResolveToolMentionTokens(user, mode, prompt)
			return e
		},
		RequireWorkflow: s.RequireWorkflowPluginForUser, EnsureProject: s.ProjectRuntime.EnsureTaskProjectActive,
		StoredLimit: s.StoredFileLimit, PendingBytes: func(userID string) int64 { return s.StorageReservations().PendingStorageBytes(userID) }, ProtectSecrets: s.ProtectTaskSecretsRaw,
		DefaultCreateEffect: func(user, project string, raw json.RawMessage) (taskapp.TaskCreatedEffect, error) {
			hook, e := s.EcommerceAgentRuntime.EcommerceCreateTaskHook(user, project, raw)
			if e != nil || hook == nil {
				return nil, e
			}
			if s.EcommerceTaskHookFactory == nil {
				return nil, taskapp.ErrUnavailable
			}
			return taskstore.TaskEffect(s.EcommerceTaskHookFactory(hook)), nil
		},
		DefaultPlatformEffect: func(t *model.Task) (taskapp.TaskCreatedEffect, error) {
			hook, e := s.EcommerceAgentRuntime.EcommercePlatformTaskHook(t)
			if e != nil || hook == nil {
				return nil, e
			}
			if s.EcommerceTaskHookFactory == nil {
				return nil, taskapp.ErrUnavailable
			}
			return taskstore.TaskEffect(s.EcommerceTaskHookFactory(hook)), nil
		},
		AdmissionTask: func(user string, a taskapp.Admission) *model.Task {
			return queue.TaskForAdmission(repo, user, queue.TaskAdmission{ID: a.ID, AgentRunID: a.AgentRunID})
		},
		MapCreateError: taskstore.MapCreateError, RecordActivity: s.AnalyticsApplication.RecordActivity, Log: s.ProjectLog, Wake: o.Wake,
		SubmitResolved: func(req taskapp.ResolvedSubmission) (*model.Task, error) {
			return creationadapter.SubmitResolved(s.CreationGeneration, req)
		},
	}
	return taskapp.NewRuntime(taskapp.Dependencies{Store: newTaskStore(taskstore.NewTaskStore(repo), s, o.Media), Models: s.ModelRuntime, Lock: locker, Grants: o.Grants, Effects: e, Terminal: o.Terminal})
}
func taskPolicy(p platform.RuntimePolicySetting) taskapp.Policy {
	return taskstore.PolicyFromRuntime(p)
}
