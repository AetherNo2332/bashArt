package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"yingce/backend/internal/agent/queue"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
	"yingce/backend/internal/tools"
)

type legacyFixtureStep16TaskCoreOptions struct {
	Service    *Host
	Repository *repository.Repository
	Store      taskapp.TaskStore
	Media      func() *taskapp.MediaRuntime
	Terminal   *taskruntime.TerminalCoordinator
	Grants     taskapp.ControlGrantor
	Wake       func()
}

func legacyFixtureNewStep16TaskCore(o legacyFixtureStep16TaskCoreOptions) (*taskapp.Runtime, error) {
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
			return legacyFixtureStep16TaskPolicy(p), e
		},
		FeatureEnabled: s.Platform().FeatureEnabled, RequireFeatures: s.RequireTaskGenerationFeaturesRaw,
		ModelAccess:           s.ModelUserAccess,
		RequireCustomChannels: func() error { return s.Platform().RequireFeature(platform.FeatureCustomChannels) },
		PrepareWorkbench: func(user string, raw json.RawMessage, prompt string) (string, json.RawMessage, error) {
			if s.EcommerceCreativeApplication == nil {
				return "", nil, taskapp.ErrUnavailable
			}
			return s.EcommerceCreativeApplication.PrepareWorkbenchTask(user, raw, prompt)
		}, PrepareEcommerce: func(intent taskapp.TaskIntent, raw json.RawMessage) (json.RawMessage, error) {
			return legacyFixtureStep16PrepareEcommerceTask(s, intent, raw)
		},
		PrepareVideo: func(user string, raw json.RawMessage) (string, json.RawMessage, bool, error) {
			v, e := s.VideoProcessingRuntime.PrepareRaw(user, raw)
			return v.Prompt, v.Input, v.Handled, e
		},
		ResolveMentions: func(user, mode, prompt string) error {
			_, e := tools.New(repo, repo).ResolveToolMentionTokens(user, mode, prompt)
			return e
		},
		RequireWorkflow: func(user, protocol string) error { return s.RequireWorkflowPluginForUser(user, protocol) }, EnsureProject: s.ProjectRuntime.EnsureTaskProjectActive,
		StoredLimit: s.StoredFileLimit, PendingBytes: func(userID string) int64 { return s.StorageReservations().PendingStorageBytes(userID) }, ProtectSecrets: s.ProtectTaskSecretsRaw,
		DefaultCreateEffect: func(user, project string, raw json.RawMessage) (taskapp.TaskCreatedEffect, error) {
			hook, e := s.EcommerceAgentRuntime.EcommerceCreateTaskHook(user, project, raw)
			if e != nil || hook == nil {
				return nil, e
			}
			if s.EcommerceTaskHookFactory == nil {
				return nil, taskapp.ErrUnavailable
			}
			return step16TimelineTaskEffect(s.EcommerceTaskHookFactory(hook)), nil
		},
		DefaultPlatformEffect: func(t *model.Task) (taskapp.TaskCreatedEffect, error) {
			hook, e := s.EcommerceAgentRuntime.EcommercePlatformTaskHook(t)
			if e != nil || hook == nil {
				return nil, e
			}
			if s.EcommerceTaskHookFactory == nil {
				return nil, taskapp.ErrUnavailable
			}
			return step16TimelineTaskEffect(s.EcommerceTaskHookFactory(hook)), nil
		},
		AdmissionTask: func(user string, a taskapp.Admission) *model.Task {
			return queue.TaskForAdmission(repo, user, queue.TaskAdmission{ID: a.ID, AgentRunID: a.AgentRunID})
		},
		MapCreateError: legacyFixtureStep16TaskCreateError, RecordActivity: s.AnalyticsApplication.RecordActivity, Log: s.ProjectLog, Wake: o.Wake,
		SubmitResolved: func(req taskapp.ResolvedSubmission) (*model.Task, error) {
			return legacyFixtureStep16ResolvedSubmission(s, req)
		},
	}
	store := o.Store
	if store == nil {
		store = step16TimelineTaskStore{Repository: repo, svc: s, media: o.Media}
	}
	return taskapp.NewRuntime(taskapp.Dependencies{Store: store, Models: s.ModelRuntime, Lock: locker, Grants: o.Grants, Effects: e, Terminal: o.Terminal})
}
func legacyFixtureStep16TaskPolicy(p platform.RuntimePolicySetting) taskapp.Policy {
	t, r := p.Task, p.Resource
	return taskapp.Policy{ActiveTaskLimit: t.ActiveTaskLimit, Resource: taskapp.ResourcePolicy{StoredFileGB: r.StoredFileGB, DailyUploadMB: r.DailyUploadMB, GeneratedFileMB: r.GeneratedFileMB, StructuredDataMB: r.StructuredDataMB, TaskDataGB: r.TaskDataGB, AssetCount: r.AssetCount, CanvasCount: r.CanvasCount, TaskCount: r.TaskCount}, Timeouts: taskapp.Timeouts{AgentStepTimeoutSeconds: t.AgentStepTimeoutSeconds, DefaultTimeoutMinutes: t.DefaultTimeoutMinutes, VideoTimeoutMinutes: t.VideoTimeoutMinutes, ImageTimeoutMinutes: t.ImageTimeoutMinutes, AudioTimeoutMinutes: t.AudioTimeoutMinutes, TextTimeoutMinutes: t.TextTimeoutMinutes}}
}
func legacyFixtureStep16TaskCreateError(err error, limit int) (error, bool) {
	message := ""
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		message = fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", limit)
	case errors.Is(err, repository.ErrInsufficientCredits):
		message = "积分不足，请先使用兑换码充值"
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		message = "所选模型已停用、归档或配置已更新，请重新选择"
	}
	if message == "" {
		return err, false
	}
	return kernel.WrapAppError(400, message, err), true
}

// These tests configure local admission only; unrelated model generation fails closed.
func step16TimelineUnavailableFeatures(string, string, string, string, string, json.RawMessage) error {
	return taskapp.ErrUnavailable
}
func step16TimelineUnavailableWorkbench(string, json.RawMessage, string) (string, json.RawMessage, error) {
	return "", nil, taskapp.ErrUnavailable
}
