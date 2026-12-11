package store

import (
	"errors"
	"time"

	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// CommitJobTask persists the task, its control binding and the drama job CAS in
// one repository transaction. Quota admission stays inside that transaction so
// no task is visible before the job points at it.
func (s *Store) CommitJobTask(commit drama.JobCommit) error {
	if s == nil || s.repo == nil || commit.Task == nil || commit.BoundJob == nil {
		return taskmod.ErrControlBindingTask
	}
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		if err := createJobTask(tx, commit); err != nil {
			return err
		}
		return tx.BindDramaJobTask(commit.BoundJob, commit.ExpectedStatus, commit.ExpectedTaskID)
	})
	return jobCommitError(err)
}

func createJobTask(tx *repository.Repository, commit drama.JobCommit) error {
	if tx == nil {
		return taskmod.ErrControlBindingTask
	}
	usage, err := tx.UserStorageUsage(commit.Task.UserID)
	if err != nil {
		return err
	}
	incoming := int64(len([]byte(commit.Task.Prompt)) + len([]byte(commit.Task.InputJSON)) + len([]byte(commit.Task.Error)))
	policy := platform.RuntimeResourcePolicy{TaskCount: commit.Admission.TaskCountLimit, TaskDataGB: commit.Admission.TaskDataGB}
	if err := taskmod.ValidateTaskQuota(usage, incoming, policy); err != nil {
		return err
	}
	hook := func(repo *repository.Repository, taskRow *model.Task) error {
		binding, err := drama.NewControlBinding(taskRow, commit.Owner, commit.Grant, time.Now())
		if err != nil {
			return err
		}
		return repo.CreateTaskControlBinding(binding)
	}
	if commit.Order != nil {
		return tx.CreateTaskWithCreditReservationAndHook(commit.Task, commit.Order, commit.Admission.ActiveTaskLimit, hook, commit.Submissions...)
	}
	return tx.CreateTaskWithActiveLimitAndHook(commit.Task, commit.Admission.ActiveTaskLimit, hook, commit.Submissions...)
}

func jobCommitError(err error) error {
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		return drama.ErrJobActiveTaskLimit
	case errors.Is(err, repository.ErrInsufficientCredits):
		return drama.ErrJobInsufficientCredits
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		return drama.ErrJobLogicalModelUnavailable
	default:
		return err
	}
}
