package drama

import (
	"context"
	"errors"
	"strings"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

var errDramaTaskControlUnavailable = errors.New("drama task control: grantor is not configured")
var ErrTaskControlUnavailable = errDramaTaskControlUnavailable

type dramaTaskResultApplier struct {
	runtime *Runtime
}

var (
	errDramaApplierUnavailable = errors.New("drama applier: service repository is unavailable")
	errDramaApplierLease       = errors.New("drama applier: execution lease does not match a drama result")
)
var ErrResultLease = errDramaApplierLease

func (a dramaTaskResultApplier) ApplyTaskResult(ctx context.Context, lease taskmod.ExecutionLease) error {
	s := a.runtime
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
	return s.repo.saveDramaProductionProgress(run.production, production.Status, run.production.Status != production.Status)
}

// dramaLeasedResult resolves the production and project the lease names and
// proves the task row belongs to the same owner and target. Every mismatch
// fails closed with the applier lease error.
func (s *Runtime) dramaLeasedResult(lease taskmod.ExecutionLease) (*model.DramaProduction, *model.Project, error) {
	if err := validateDramaResultLease(lease); err != nil {
		return nil, nil, err
	}
	production, err := s.repo.dramaProduction(lease.Target.ID)
	if err != nil || production == nil || production.ProjectID != lease.Target.ID || production.UserID != lease.Owner.ID {
		return nil, nil, errDramaApplierLease
	}
	project, err := s.repo.projectForUser(lease.Owner.ID, lease.Target.ID)
	if err != nil || project == nil || project.UserID != lease.Owner.ID {
		return nil, nil, errDramaApplierLease
	}
	row, err := s.repo.task(strings.TrimSpace(string(lease.TaskID)))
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
	if lease.Target.Kind != KindProject || strings.TrimSpace(lease.Target.ID) == "" {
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
func (s *Runtime) dramaJobForRunningTask(projectID, taskID string) (*model.DramaJob, error) {
	jobs, err := s.repo.dramaJobsByStatus(projectID, model.DramaJobRunning)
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
func (s *Runtime) dramaResultLease(ctx context.Context, projectID string) (func(), bool, error) {
	if nilPort(s.coordinator) {
		return func() {}, false, errDramaApplierUnavailable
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
