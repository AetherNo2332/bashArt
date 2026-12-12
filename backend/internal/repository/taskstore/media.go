// Package taskstore adapts repository task/media persistence to the task
// application ports. It owns the persistence error mapping so the capability
// package never imports repository or gorm.
package taskstore

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// Store implements taskapp.MediaStore on top of one repository handle.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ taskapp.MediaStore = Store{}

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) Store { return Store{Repository: repo} }

type storeError struct{ cause, target error }

func (e *storeError) Error() string        { return e.cause.Error() }
func (e *storeError) Unwrap() error        { return e.cause }
func (e *storeError) Is(target error) bool { return target == e.target }

// WrapError keeps cause reachable through errors.Unwrap while reporting target
// from errors.Is. It marks task application sentinels that do not originate
// from a repository error.
func WrapError(err, target error) error {
	if err == nil {
		return nil
	}
	return &storeError{cause: err, target: target}
}

func mediaError(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, taskapp.ErrMediaNotFound},
		{repository.ErrTaskStateConflict, taskapp.ErrMediaStateConflict},
		{repository.ErrTaskProviderRecoveryConflict, taskapp.ErrProviderRecoveryConflict},
		{repository.ErrTaskMediaCleaned, taskapp.ErrMediaCleaned},
		{repository.ErrResourceCleanupStillReferenced, taskapp.ErrMediaStillReferenced},
		{repository.ErrResourceCleanupSetChanged, taskapp.ErrMediaCleanupChanged},
	} {
		if errors.Is(err, pair[0]) {
			return WrapError(err, pair[1])
		}
	}
	return err
}

func (s Store) Task(id string) (*model.Task, error) {
	v, e := s.Repository.Task(id)
	return v, mediaError(e)
}
func (s Store) TaskForUser(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForUser(user, id)
	return v, mediaError(e)
}
func (s Store) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, mediaError(e)
}
func (s Store) ProjectForUser(user, id string) (*model.Project, error) {
	v, e := s.Repository.ProjectForUser(user, id)
	return v, mediaError(e)
}
func (s Store) APICallLog(id string) (*model.ApiCallLog, error) {
	v, e := s.Repository.APICallLog(id)
	return v, mediaError(e)
}
func (s Store) TaskForDirectOutput(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForDirectOutput(user, id)
	return v, mediaError(e)
}
func (s Store) RequeueTaskMediaRecovery(t *model.Task, raw string) error {
	return mediaError(s.Repository.RequeueTaskMediaRecovery(t, raw))
}
func (s Store) SaveTaskMediaCheckpoint(t *model.Task, raw, stage string) error {
	return mediaError(s.Repository.SaveTaskMediaCheckpoint(t, raw, stage))
}
func (s Store) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	return mediaError(s.Repository.DeferRunningTaskForProviderPoll(id, owner, stage, delay))
}
func (s Store) ClaimFailedTaskProviderRecovery(id, user, owner string, ttl time.Duration) error {
	return mediaError(s.Repository.ClaimFailedTaskProviderRecovery(id, user, owner, ttl))
}
func (s Store) DeleteTaskMediaMirror(user, task, output string, keep bool, r *model.Resource, jobs []model.ResourceDeletionJob) error {
	return mediaError(s.Repository.DeleteTaskMediaMirror(user, task, output, keep, r, jobs))
}
func (s Store) ChannelProxy(id string) (string, error) {
	v, e := s.Repository.SystemChannel(id)
	if e != nil {
		return "", e
	}
	return v.ProxyURL, nil
}
