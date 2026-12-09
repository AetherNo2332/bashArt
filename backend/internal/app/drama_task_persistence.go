package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	dramadomain "yingce/backend/internal/drama"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	dramaadapter "yingce/backend/internal/taskadapters/drama"
)

// errDramaTaskControlUnavailable fails a drama submission closed when the
// composition root did not inject the task control plane. Every drama job
// declares its production target, so a binding-free fallback would silently
// disable control-plane execution and result delivery.
var errDramaTaskControlUnavailable = errors.New("drama task control: grantor is not configured")

func (s *Service) createDramaRenderTask(project *model.Project, timeline renderProject, job *model.DramaJob) (*model.Task, bool, error) {
	if s.dramaTaskHook != nil {
		task, err := s.dramaTaskHook(project.UserID, CreateTaskRequest{Type: model.TaskTypeTimelineRender}, &timeline)
		return task, false, err
	}
	task, err := s.CreateTimelineRenderTask(project.UserID, TimelineRenderCreateRequest{ProjectID: project.ID, Timeline: timeline, prepareOnly: true})
	if err != nil {
		return nil, false, err
	}
	task, err = s.persistDramaTask(job, task, nil)
	return task, false, err
}

// dramaSubmissionGrant is the authority minted for one drama job submission.
// The grant is built from the server-side principal only; callers cannot pass
// an owner or target.
type dramaSubmissionGrant struct {
	principal identity.Principal
	grant     identity.Grant
}

// apply stamps the durable task row with the same authority tuple the binding
// row carries. Control-plane claim and lease fencing read these columns, so a
// submission that writes only the binding would still fail TaskForExecution.
func (g *dramaSubmissionGrant) apply(task *model.Task) {
	if g == nil || task == nil {
		return
	}
	task.OwnerKind = string(g.principal.Owner.Kind)
	task.TargetKind = string(g.grant.Target.Kind)
	task.TargetID = g.grant.Target.ID
	task.ConsumerKind = string(dramadomain.Consumer)
	task.GrantID = g.grant.ID
	task.ControlEpoch = g.grant.Epoch
}

// dramaSubmissionControl authorizes the job's production before anything is
// written and returns the grant the same transaction binds to. A missing
// grantor, an unowned production, or an inactive account fails the submission
// before a task row exists.
func (s *Service) dramaSubmissionControl(job *model.DramaJob, task *model.Task) (*dramaSubmissionGrant, error) {
	if s == nil || s.repo == nil || s.taskControl == nil {
		return nil, errDramaTaskControlUnavailable
	}
	if job == nil || task == nil || strings.TrimSpace(task.UserID) == "" {
		return nil, taskmod.ErrControlBindingTask
	}
	if strings.TrimSpace(job.ProjectID) == "" || strings.TrimSpace(task.ProjectID) != strings.TrimSpace(job.ProjectID) {
		return nil, taskmod.ErrControlBindingTarget
	}
	principal, err := s.TaskPrincipal(task.UserID)
	if err != nil {
		return nil, err
	}
	grant, err := s.taskControl.GrantForTarget(context.Background(), principal, dramadomain.TargetForProject(job.ProjectID))
	if err != nil {
		return nil, err
	}
	return &dramaSubmissionGrant{principal: principal, grant: grant}, nil
}

func (s *Service) persistDramaTask(job *model.DramaJob, task *model.Task, order *model.BillingOrder, submission ...*model.PlatformSubmission) (*model.Task, error) {
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return nil, err
	}
	control, err := s.dramaSubmissionControl(job, task)
	if err != nil {
		return nil, err
	}
	control.apply(task)
	if order != nil {
		task.BillingOrderID = order.ID
	}
	bound := *job
	bound.Status, bound.TaskID, bound.CostMicrocredits = model.DramaJobRunning, task.ID, 0
	if bound.StartedAt == nil {
		// 精简续任务沿用作业原来的开始时间，队列里的耗时不被截断。
		now := time.Now()
		bound.StartedAt = &now
	}
	// 任务、计费预留、控制面绑定和作业绑定在同一事务中提交，提交前不会唤醒 dispatcher。
	// 绑定只在作业仍是派发前读到的状态时生效；期间被取消或重试则整笔回滚，不留下已扣费却没人认领的任务。
	hook := func(tx *repository.Repository, row *model.Task) error {
		binding, bindErr := dramadomain.NewControlBinding(row, control.principal.Owner, control.grant, time.Now())
		if bindErr != nil {
			return bindErr
		}
		return tx.CreateTaskControlBinding(binding)
	}
	s.storageMu.Lock()
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		if err := createTaskWithStorageQuotaRepository(repo, task, order, policy, hook, submission...); err != nil {
			return err
		}
		return repo.BindDramaJobTask(&bound, job.Status, job.TaskID)
	})
	s.storageMu.Unlock()
	if errors.Is(err, repository.ErrActiveTaskLimit) {
		return nil, BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", policy.Task.ActiveTaskLimit))
	}
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return nil, BadAuthRequest("积分不足，请先使用兑换码充值")
	}
	if errors.Is(err, repository.ErrLogicalModelUnavailable) {
		return nil, BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	*job = bound
	s.AnalyticsApplication.RecordActivity(task.UserID, "task", 1)
	_ = s.log(task.UserID, task.ID, "info", "短剧任务已进入队列并绑定作业", "")
	s.wakeTaskDispatcher()
	return taskForOutput(*task), nil
}

// DramaTaskResultApplier returns the drama result writer the composition root
// wires into dramaadapter.NewMaterializer. The applier derives authority only
// from the validated ExecutionLease and delegates to the scheduler's own
// result path, so a routed result and a scheduler tick cannot apply twice.
func (s *Service) DramaTaskResultApplier() dramaadapter.ResultApplier {
	return dramaTaskResultApplier{service: s}
}

type dramaTaskResultApplier struct {
	service *Service
}

var (
	errDramaApplierUnavailable = errors.New("drama applier: service repository is unavailable")
	errDramaApplierLease       = errors.New("drama applier: execution lease does not match a drama result")
)

func (a dramaTaskResultApplier) ApplyTaskResult(ctx context.Context, lease taskmod.ExecutionLease) error {
	s := a.service
	if s == nil || s.repo == nil {
		return errDramaApplierUnavailable
	}
	if ctx == nil || ctx.Err() != nil {
		return errDramaApplierLease
	}
	production, project, err := s.dramaLeasedResult(lease)
	if err != nil {
		return err
	}
	release, acquired, err := s.dramaResultLease(ctx, lease.Target.ID)
	if err != nil {
		return err
	}
	if !acquired {
		// The scheduler holds the production lease and applies the same terminal
		// row on its own tick; racing it would write the result twice.
		return nil
	}
	defer release()
	// 作业在拿到租约之后再读：租约保证没有并发调度轮次，已经结算的作业不会再被应用一次。
	job, err := s.dramaJobForRunningTask(lease.Target.ID, strings.TrimSpace(string(lease.TaskID)))
	if err != nil {
		return err
	}
	if job == nil {
		// The scheduler already settled this job, or a continuation replaced the
		// task. Delivery is idempotent by task identity, so a replay is a no-op.
		return nil
	}
	run := &dramaRun{
		s: s, production: production, project: project,
		settings: parseDramaSettings(production.SettingsJSON),
		meta:     parseDramaBibleMeta(production.BibleJSON),
	}
	if err := run.syncRunningJob(job); err != nil {
		// 账单未结算等可延后状态由调度循环下一轮重试同一终态行，投递侧不把它记成失败。
		var deferred *dramaSyncDeferred
		var pending *dramaPendingBilling
		if errors.As(err, &deferred) || errors.As(err, &pending) {
			return nil
		}
		return err
	}
	return s.repo.SaveDramaProductionProgress(run.production, production.Status, run.production.Status != production.Status)
}

// dramaLeasedResult resolves the production and project the lease names and
// proves the task row belongs to the same owner and target. Every mismatch
// fails closed with the applier lease error.
func (s *Service) dramaLeasedResult(lease taskmod.ExecutionLease) (*model.DramaProduction, *model.Project, error) {
	if err := validateDramaResultLease(lease); err != nil {
		return nil, nil, err
	}
	production, err := s.repo.DramaProduction(lease.Target.ID)
	if err != nil || production == nil || production.ProjectID != lease.Target.ID || production.UserID != lease.Owner.ID {
		return nil, nil, errDramaApplierLease
	}
	project, err := s.repo.ProjectForUser(lease.Owner.ID, lease.Target.ID)
	if err != nil || project == nil || project.UserID != lease.Owner.ID {
		return nil, nil, errDramaApplierLease
	}
	row, err := s.repo.Task(strings.TrimSpace(string(lease.TaskID)))
	if err != nil || !dramaTerminalTaskMatchesLease(row, lease) {
		return nil, nil, errDramaApplierLease
	}
	return production, project, nil
}

func validateDramaResultLease(lease taskmod.ExecutionLease) error {
	if strings.TrimSpace(string(lease.TaskID)) == "" {
		return errDramaApplierLease
	}
	if lease.Owner.Kind != identity.OwnerUser || strings.TrimSpace(lease.Owner.ID) == "" {
		return errDramaApplierLease
	}
	if lease.Target.Kind != dramaadapter.KindDramaProject || strings.TrimSpace(lease.Target.ID) == "" {
		return errDramaApplierLease
	}
	return nil
}

func dramaTerminalTaskMatchesLease(row *model.Task, lease taskmod.ExecutionLease) bool {
	if row == nil || row.UserID != lease.Owner.ID || row.ProjectID != lease.Target.ID {
		return false
	}
	switch row.Status {
	case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
		return true
	default:
		return false
	}
}

// dramaJobForRunningTask resolves the one running job bound to a terminal task.
// A job that already moved on (settled or rebound to a continuation) returns
// nil so duplicate delivery cannot rewrite the production.
func (s *Service) dramaJobForRunningTask(projectID, taskID string) (*model.DramaJob, error) {
	jobs, err := s.repo.DramaJobsByStatus(projectID, model.DramaJobRunning)
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if jobs[i].TaskID == taskID {
			return &jobs[i], nil
		}
	}
	return nil, nil
}

// dramaResultLease serializes the applier with the drama scheduler tick for the
// same production. Without a coordinator (unit fixtures) the applier runs
// directly; production always wires one.
func (s *Service) dramaResultLease(ctx context.Context, projectID string) (func(), bool, error) {
	if s.coordinator == nil {
		return func() {}, true, nil
	}
	release, acquired, err := s.coordinator.Acquire(ctx, "drama:"+projectID, 1, dramaLeaseTTL)
	if err != nil || !acquired {
		if release != nil {
			release()
		}
		return func() {}, false, err
	}
	return release, true, nil
}
