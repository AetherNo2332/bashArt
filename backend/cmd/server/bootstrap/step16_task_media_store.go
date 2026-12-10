package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type step16MediaStore struct{ *repository.Repository }

var _ taskapp.MediaStore = step16MediaStore{}

type step16MediaStoreError struct{ cause, target error }

func (e *step16MediaStoreError) Error() string        { return e.cause.Error() }
func (e *step16MediaStoreError) Unwrap() error        { return e.cause }
func (e *step16MediaStoreError) Is(target error) bool { return target == e.target }
func step16MediaError(err error) error {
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
			return &step16MediaStoreError{err, pair[1]}
		}
	}
	return err
}
func (s step16MediaStore) Task(id string) (*model.Task, error) {
	v, e := s.Repository.Task(id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) TaskForUser(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForUser(user, id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) ProjectForUser(user, id string) (*model.Project, error) {
	v, e := s.Repository.ProjectForUser(user, id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) APICallLog(id string) (*model.ApiCallLog, error) {
	v, e := s.Repository.APICallLog(id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) TaskForDirectOutput(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForDirectOutput(user, id)
	return v, step16MediaError(e)
}
func (s step16MediaStore) RequeueTaskMediaRecovery(t *model.Task, raw string) error {
	return step16MediaError(s.Repository.RequeueTaskMediaRecovery(t, raw))
}
func (s step16MediaStore) SaveTaskMediaCheckpoint(t *model.Task, raw, stage string) error {
	return step16MediaError(s.Repository.SaveTaskMediaCheckpoint(t, raw, stage))
}
func (s step16MediaStore) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	return step16MediaError(s.Repository.DeferRunningTaskForProviderPoll(id, owner, stage, delay))
}
func (s step16MediaStore) ClaimFailedTaskProviderRecovery(id, user, owner string, ttl time.Duration) error {
	return step16MediaError(s.Repository.ClaimFailedTaskProviderRecovery(id, user, owner, ttl))
}
func (s step16MediaStore) DeleteTaskMediaMirror(user, task, output string, keep bool, r *model.Resource, jobs []model.ResourceDeletionJob) error {
	return step16MediaError(s.Repository.DeleteTaskMediaMirror(user, task, output, keep, r, jobs))
}
func (s step16MediaStore) ChannelProxy(id string) (string, error) {
	v, e := s.Repository.SystemChannel(id)
	if e != nil {
		return "", e
	}
	return v.ProxyURL, nil
}
