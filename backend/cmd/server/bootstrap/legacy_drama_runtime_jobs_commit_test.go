package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type dramaIntegrationGrant struct {
	principal identity.Principal
	grant     identity.Grant
}

func (s *dramaIntegrationJobs) submissionGrant(job *model.DramaJob, row *model.Task) (dramaIntegrationGrant, error) {
	if job == nil || row == nil || strings.TrimSpace(row.UserID) == "" {
		return dramaIntegrationGrant{}, taskmod.ErrControlBindingTask
	}
	if strings.TrimSpace(job.ProjectID) == "" || strings.TrimSpace(row.ProjectID) != strings.TrimSpace(job.ProjectID) {
		return dramaIntegrationGrant{}, taskmod.ErrControlBindingTarget
	}
	principal, err := s.options.Service.TaskPrincipal(row.UserID)
	if err != nil {
		return dramaIntegrationGrant{}, err
	}
	grant, err := s.options.Service.GrantTaskTarget(context.Background(), principal, drama.TargetForProject(job.ProjectID))
	if errors.Is(err, errTaskControlUnavailable) {
		return dramaIntegrationGrant{}, drama.ErrTaskControlUnavailable
	}
	return dramaIntegrationGrant{principal: principal, grant: grant}, err
}

func (g dramaIntegrationGrant) stamp(row *model.Task) {
	row.OwnerKind = string(g.principal.Owner.Kind)
	row.TargetKind = string(g.grant.Target.Kind)
	row.TargetID = g.grant.Target.ID
	row.ConsumerKind = string(drama.Consumer)
	row.GrantID = g.grant.ID
	row.ControlEpoch = g.grant.Epoch
}

func (s *dramaIntegrationJobs) CommitJobTask(job *model.DramaJob, row *model.Task, order *model.BillingOrder, submission ...*model.PlatformSubmission) (*model.Task, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	policy, err := s.options.Service.Platform().RuntimePolicy()
	if err != nil {
		return nil, err
	}
	control, err := s.submissionGrant(job, row)
	if err != nil {
		return nil, err
	}
	control.stamp(row)
	if order != nil {
		row.BillingOrderID = order.ID
	}
	bound := *job
	bound.Status, bound.TaskID, bound.CostMicrocredits = model.DramaJobRunning, row.ID, 0
	if bound.StartedAt == nil {
		now := time.Now()
		bound.StartedAt = &now
	}
	hook := func(tx *repository.Repository, task *model.Task) error {
		binding, err := drama.NewControlBinding(task, control.principal.Owner, control.grant, time.Now())
		if err != nil {
			return err
		}
		return tx.CreateTaskControlBinding(binding)
	}
	locker := s.options.Service.ResourceStorageLocker()
	locker.Lock()
	err = s.options.Repository.Transaction(func(tx *repository.Repository) error {
		if err := createDramaIntegrationTask(tx, row, order, policy, hook, submission...); err != nil {
			return err
		}
		return tx.BindDramaJobTask(&bound, job.Status, job.TaskID)
	})
	locker.Unlock()
	if err = dramaIntegrationCommitError(err, policy.Task.ActiveTaskLimit); err != nil {
		return nil, err
	}
	*job = bound
	s.options.Service.AnalyticsApplication.RecordActivity(row.UserID, "task", 1)
	_ = s.options.Repository.Create(&model.TaskLog{ID: kernel.NewID(), UserID: row.UserID, TaskID: row.ID, TraceID: row.TraceID, RequestID: row.RequestID, Level: "info", Message: "短剧任务已进入队列并绑定作业"})
	s.options.Worker.WakeDispatcher()
	output := taskmod.PublicTask(*row)
	return &output, nil
}

func dramaIntegrationCommitError(err error, limit int) error {
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		return kernel.BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", limit))
	case errors.Is(err, repository.ErrInsufficientCredits):
		return kernel.BadAuthRequest("积分不足，请先使用兑换码充值")
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		return kernel.BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	default:
		return err
	}
}
