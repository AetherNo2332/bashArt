package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type mediaStore struct{ *repository.Repository }

var _ taskapp.MediaStore = mediaStore{}

type mediaStoreError struct{ cause, target error }

func (e *mediaStoreError) Error() string        { return e.cause.Error() }
func (e *mediaStoreError) Unwrap() error        { return e.cause }
func (e *mediaStoreError) Is(target error) bool { return target == e.target }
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
			return &mediaStoreError{err, pair[1]}
		}
	}
	return err
}
func (s mediaStore) Task(id string) (*model.Task, error) {
	v, e := s.Repository.Task(id)
	return v, mediaError(e)
}
func (s mediaStore) TaskForUser(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForUser(user, id)
	return v, mediaError(e)
}
func (s mediaStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, mediaError(e)
}
func (s mediaStore) ProjectForUser(user, id string) (*model.Project, error) {
	v, e := s.Repository.ProjectForUser(user, id)
	return v, mediaError(e)
}
func (s mediaStore) APICallLog(id string) (*model.ApiCallLog, error) {
	v, e := s.Repository.APICallLog(id)
	return v, mediaError(e)
}
func (s mediaStore) TaskForDirectOutput(user, id string) (*model.Task, error) {
	v, e := s.Repository.TaskForDirectOutput(user, id)
	return v, mediaError(e)
}
func (s mediaStore) RequeueTaskMediaRecovery(t *model.Task, raw string) error {
	return mediaError(s.Repository.RequeueTaskMediaRecovery(t, raw))
}
func (s mediaStore) SaveTaskMediaCheckpoint(t *model.Task, raw, stage string) error {
	return mediaError(s.Repository.SaveTaskMediaCheckpoint(t, raw, stage))
}
func (s mediaStore) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	return mediaError(s.Repository.DeferRunningTaskForProviderPoll(id, owner, stage, delay))
}
func (s mediaStore) ClaimFailedTaskProviderRecovery(id, user, owner string, ttl time.Duration) error {
	return mediaError(s.Repository.ClaimFailedTaskProviderRecovery(id, user, owner, ttl))
}
func (s mediaStore) DeleteTaskMediaMirror(user, task, output string, keep bool, r *model.Resource, jobs []model.ResourceDeletionJob) error {
	return mediaError(s.Repository.DeleteTaskMediaMirror(user, task, output, keep, r, jobs))
}
func (s mediaStore) ChannelProxy(id string) (string, error) {
	v, e := s.Repository.SystemChannel(id)
	if e != nil {
		return "", e
	}
	return v.ProxyURL, nil
}
