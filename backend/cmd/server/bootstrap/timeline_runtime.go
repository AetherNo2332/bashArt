package bootstrap

import (
	"errors"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	timelineapp "yingce/backend/internal/timeline/application"
)

type timelineStore struct{ repo *repository.Repository }
type timelineError struct{ cause error }

func (e timelineError) Error() string        { return e.cause.Error() }
func (e timelineError) Unwrap() error        { return e.cause }
func (e timelineError) Is(target error) bool { return target == timelineapp.ErrTaskStateConflict }
func timelineStoreError(err error) error {
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return timelineError{err}
	}
	return err
}
func (s timelineStore) SaveCompletion(task *model.Task, expected model.TaskStatus) error {
	return timelineStoreError(s.repo.SaveTaskCompletion(task, expected, nil))
}
func (s timelineStore) UpdateTerminal(id, owner string, expected, status model.TaskStatus, stage, message string, at time.Time) (bool, error) {
	ok, err := s.repo.UpdateTaskTerminalState(id, owner, expected, status, stage, message, at)
	return ok, timelineStoreError(err)
}
func (s timelineStore) UpdateProgress(id, owner, stage string, value int) error {
	return timelineStoreError(s.repo.UpdateTaskProgressForLease(id, owner, stage, value))
}
func newTimelineRuntime(repo *repository.Repository, svc *Host, submit timelineapp.SubmissionPort) (*timelineapp.Service, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, timelineapp.ErrUnavailable
	}
	return timelineapp.New(timelineStore{repo}, svc.ResourceService, submit, timelineapp.Effects{Draining: svc.IsDraining,
		RequireTranscription: func() error { return svc.Platform().RequireFeature(platform.FeatureTimelineTranscription) },
		Policy:               func() error { _, err := svc.Platform().RuntimePolicy(); return err },
		Log:                  svc.ProjectLog})
}
