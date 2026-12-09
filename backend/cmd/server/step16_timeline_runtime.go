package main

import (
	"errors"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	timelineapp "yingce/backend/internal/timeline/application"
)

type step16TimelineStore struct{ repo *repository.Repository }
type step16TimelineError struct{ cause error }

func (e step16TimelineError) Error() string        { return e.cause.Error() }
func (e step16TimelineError) Unwrap() error        { return e.cause }
func (e step16TimelineError) Is(target error) bool { return target == timelineapp.ErrTaskStateConflict }
func step16TimelineStoreError(err error) error {
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return step16TimelineError{err}
	}
	return err
}
func (s step16TimelineStore) SaveCompletion(task *model.Task, expected model.TaskStatus) error {
	return step16TimelineStoreError(s.repo.SaveTaskCompletion(task, expected, nil))
}
func (s step16TimelineStore) UpdateTerminal(id, owner string, expected, status model.TaskStatus, stage, message string, at time.Time) (bool, error) {
	ok, err := s.repo.UpdateTaskTerminalState(id, owner, expected, status, stage, message, at)
	return ok, step16TimelineStoreError(err)
}
func (s step16TimelineStore) UpdateProgress(id, owner, stage string, value int) error {
	return step16TimelineStoreError(s.repo.UpdateTaskProgressForLease(id, owner, stage, value))
}
func newStep16TimelineRuntime(repo *repository.Repository, svc *service.Service, submit timelineapp.SubmissionPort) (*timelineapp.Service, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, timelineapp.ErrUnavailable
	}
	return timelineapp.New(step16TimelineStore{repo}, svc.ResourceService, submit, timelineapp.Effects{Draining: svc.IsDraining,
		RequireTranscription: func() error { return svc.Platform().RequireFeature(platform.FeatureTimelineTranscription) },
		Policy:               func() error { _, err := svc.Platform().RuntimePolicy(); return err },
		Log:                  svc.ProjectLog})
}
