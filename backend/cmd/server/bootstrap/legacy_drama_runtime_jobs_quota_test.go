package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/timeline"
)

// This is the original quota admission primitive, inside the same outer
// transaction as the drama job CAS. No task is made visible before binding.
func createDramaIntegrationTask(repo *repository.Repository, row *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting, hook repository.TaskCreateHook, submission ...*model.PlatformSubmission) error {
	if repo == nil || row == nil {
		return taskmod.ErrControlBindingTask
	}
	usage, err := repo.UserStorageUsage(row.UserID)
	if err != nil {
		return err
	}
	incoming := int64(len([]byte(row.Prompt)) + len([]byte(row.InputJSON)) + len([]byte(row.Error)))
	if err := taskmod.ValidateTaskQuota(usage, incoming, policy.Resource); err != nil {
		return err
	}
	if order != nil {
		return repo.CreateTaskWithCreditReservationAndHook(row, order, policy.Task.ActiveTaskLimit, hook, submission...)
	}
	return repo.CreateTaskWithActiveLimitAndHook(row, policy.Task.ActiveTaskLimit, hook, submission...)
}

func (s *dramaIntegrationJobs) CreateRenderTask(project *model.Project, plan timeline.RenderProject, job *model.DramaJob) (*model.Task, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if project == nil || job == nil {
		return nil, false, taskmod.ErrControlBindingTarget
	}
	if s.options.Worker.IsDraining() {
		return nil, false, &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	if !timeline.BuildRenderPlan(plan).HasMedia {
		return nil, false, kernel.BadAuthRequest("时间线没有可渲染的媒体片段")
	}
	// The former prepare-only path reads policy before building the task; retain
	// this readiness check even though CommitJobTask reads the current policy.
	if _, err := s.options.Service.Platform().RuntimePolicy(); err != nil {
		return nil, false, err
	}
	input, err := json.Marshal(struct {
		ProjectID string                 `json:"projectId"`
		Timeline  timeline.RenderProject `json:"timeline"`
	}{ProjectID: strings.TrimSpace(project.ID), Timeline: plan})
	if err != nil {
		return nil, false, err
	}
	row := &model.Task{ID: kernel.NewID(), UserID: project.UserID, ProjectID: strings.TrimSpace(project.ID), Type: model.TaskTypeTimelineRender, Status: model.TaskStatusQueued, Stage: "等待队列调度", Progress: 5, Prompt: "时间线渲染", Provider: "local", Model: "ffmpeg", InputJSON: string(input)}
	row, err = s.CommitJobTask(job, row, nil)
	return row, false, err
}
