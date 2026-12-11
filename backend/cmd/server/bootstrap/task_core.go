package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/queue"
	"yingce/backend/internal/ecommerceagent"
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
	e := taskapp.CreationEffects{NewID: kernel.NewID, Draining: s.IsDraining,
		Policy: func(ctx context.Context) (taskapp.Policy, error) {
			p, e := platform.New(repo.WithContext(ctx), s.PlatformCoordinator(), nil).RuntimePolicy()
			return taskPolicy(p), e
		},
		FeatureEnabled: s.Platform().FeatureEnabled, RequireFeatures: s.RequireTaskGenerationFeaturesRaw,
		ModelAccess:           s.ModelUserAccess,
		RequireCustomChannels: func() error { return s.Platform().RequireFeature(platform.FeatureCustomChannels) },
		PrepareWorkbench:      s.PrepareWorkbenchTask, PrepareEcommerce: func(intent taskapp.TaskIntent, raw json.RawMessage) (json.RawMessage, error) {
			return prepareEcommerceTask(s, intent, raw)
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
		MapCreateError: taskCreateError, RecordActivity: s.AnalyticsApplication.RecordActivity, Log: s.ProjectLog, Wake: o.Wake,
		SubmitResolved: func(req taskapp.ResolvedSubmission) (*model.Task, error) { return resolvedSubmission(s, req) },
	}
	return taskapp.NewRuntime(taskapp.Dependencies{Store: newTaskStore(taskstore.NewTaskStore(repo), s, o.Media), Models: s.ModelRuntime, Lock: locker, Grants: o.Grants, Effects: e, Terminal: o.Terminal})
}
func taskPolicy(p platform.RuntimePolicySetting) taskapp.Policy {
	t, r := p.Task, p.Resource
	return taskapp.Policy{ActiveTaskLimit: t.ActiveTaskLimit, Resource: taskapp.ResourcePolicy{StoredFileGB: r.StoredFileGB, DailyUploadMB: r.DailyUploadMB, GeneratedFileMB: r.GeneratedFileMB, StructuredDataMB: r.StructuredDataMB, TaskDataGB: r.TaskDataGB, AssetCount: r.AssetCount, CanvasCount: r.CanvasCount, TaskCount: r.TaskCount}, Timeouts: taskapp.Timeouts{AgentStepTimeoutSeconds: t.AgentStepTimeoutSeconds, DefaultTimeoutMinutes: t.DefaultTimeoutMinutes, VideoTimeoutMinutes: t.VideoTimeoutMinutes, ImageTimeoutMinutes: t.ImageTimeoutMinutes, AudioTimeoutMinutes: t.AudioTimeoutMinutes, TextTimeoutMinutes: t.TextTimeoutMinutes}}
}
func taskCreateError(err error, limit int) (error, bool) {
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
func prepareEcommerceTask(s *Host, intent taskapp.TaskIntent, raw json.RawMessage) (json.RawMessage, error) {
	var input map[string]any
	if err := decodeTaskWire(raw, &input); err != nil {
		return nil, err
	}
	metadata, _ := input["metadata"].(map[string]any)
	source, _ := metadata["source"].(string)
	stage, _ := metadata["stage"].(string)
	if source != "ecommerce-agent" || (stage != "planning" && stage != "creative-directions" && stage != "product-understanding") {
		return raw, nil
	}
	setting, err := s.EcommerceAgentSetting()
	if err != nil {
		return nil, err
	}
	ref := setting.VisionRef()
	thinking := setting.VisionThinkingLevel
	if stage == "planning" {
		ref = setting.PlanningRef()
		thinking = setting.ThinkingLevel
	}
	matches, err := ecommerceagent.TaskUsesModel(ref, intent.LogicalModelID, raw)
	if err != nil {
		return nil, err
	}
	if !matches {
		if stage == "planning" {
			return nil, kernel.InvalidModelSelection("电商 Agent 策划模型已由管理员更新，请刷新页面后重试")
		}
		return nil, kernel.InvalidModelSelection("电商 Agent 识图模型已由管理员更新，请刷新页面后重试")
	}
	options, _ := input["textOptions"].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	options["thinkingLevel"] = kernel.DefaultString(strings.TrimSpace(thinking), "auto")
	input["textOptions"] = options
	return json.Marshal(input)
}
