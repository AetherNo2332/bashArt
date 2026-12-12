// Package timelinestore adapts repository task-state persistence to the
// timeline application store port.
package timelinestore

import (
	"errors"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	timelineapp "yingce/backend/internal/timeline/application"
)

// Store implements timelineapp.Store on top of one repository handle.
type Store struct{ repo *repository.Repository }

var _ timelineapp.Store = Store{}

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) Store { return Store{repo: repo} }

type storeError struct{ cause error }

func (e storeError) Error() string        { return e.cause.Error() }
func (e storeError) Unwrap() error        { return e.cause }
func (e storeError) Is(target error) bool { return target == timelineapp.ErrTaskStateConflict }

func timelineStoreError(err error) error {
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return storeError{err}
	}
	return err
}

func (s Store) SaveCompletion(task *model.Task, expected model.TaskStatus) error {
	return timelineStoreError(s.repo.SaveTaskCompletion(task, expected, nil))
}
func (s Store) UpdateTerminal(id, owner string, expected, status model.TaskStatus, stage, message string, at time.Time) (bool, error) {
	ok, err := s.repo.UpdateTaskTerminalState(id, owner, expected, status, stage, message, at)
	return ok, timelineStoreError(err)
}
func (s Store) UpdateProgress(id, owner, stage string, value int) error {
	return timelineStoreError(s.repo.UpdateTaskProgressForLease(id, owner, stage, value))
}
