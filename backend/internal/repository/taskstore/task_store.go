package taskstore

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// TaskStore adapts one repository handle to the task application's atomic
// admission, quota and system-selection ports. The handle may be root or
// transaction scoped; the caller owns that choice.
type TaskStore struct{ *repository.Repository }

var (
	_ taskapp.TaskStore            = TaskStore{}
	_ taskapp.TransactionTaskStore = TaskStore{}
	_ taskapp.AttemptStore         = TaskStore{}
	_ taskapp.SystemSelectionStore = TaskStore{}
)

// NewTaskStore returns a task store over repo, which must be non-nil and may be
// root or transaction scoped.
func NewTaskStore(repo *repository.Repository) TaskStore {
	return TaskStore{Repository: repo}
}

func (s TaskStore) UserStorageUsage(user string) (taskapp.StorageUsage, error) {
	v, e := s.Repository.UserStorageUsage(user)
	return taskapp.StorageUsage{AssetCount: v.AssetCount, AssetBytes: v.AssetBytes, CanvasCount: v.CanvasCount, CanvasBytes: v.CanvasBytes, TaskCount: v.TaskCount, TaskBytes: v.TaskBytes}, e
}

func (s TaskStore) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, record *model.PlatformSubmission) error {
	var records []*model.PlatformSubmission
	if record != nil {
		records = append(records, record)
	}
	return s.createAdmittedTask(t, o, limit, effect, records...)
}

func (s TaskStore) createAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, records ...*model.PlatformSubmission) error {
	if s.Repository == nil || t == nil {
		return taskapp.ErrUnavailable
	}
	var hook repository.TaskCreateHook
	if effect != nil {
		hook = func(tx *repository.Repository, t *model.Task) error {
			return effect(context.Background(), Tx{repo: tx}, t)
		}
	}
	if o != nil {
		return s.Repository.CreateTaskWithCreditReservationAndHook(t, o, limit, hook, records...)
	}
	return s.Repository.CreateTaskWithActiveLimitAndHook(t, limit, hook, records...)
}

func (s TaskStore) ChannelModelState(channel, key string) (json.RawMessage, error) {
	m, err := s.Repository.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, err
	}
	return logicalmodel.EncodeChannelModelState(*m)
}

// SaveCompletion is intentionally unavailable on the bare store: completion
// registration needs composition-scoped resource and project writers. The
// bootstrap store overrides this method with the scoped completion path.
func (TaskStore) SaveCompletion(*model.Task, model.TaskStatus, []model.Result, func(taskapp.CompletionTxPort) error) error {
	return taskapp.ErrUnavailable
}

// CompletionWriter is the root completion write over this store's repository.
// register receives the exact transaction handle; implementations must never
// substitute the root repository for it.
type CompletionWriter interface {
	SaveTaskCompletion(*model.Task, model.TaskStatus, []model.Result, func(*repository.Repository) error) error
}

func (s TaskStore) SaveTaskCompletion(t *model.Task, expected model.TaskStatus, results []model.Result, register func(*repository.Repository) error) error {
	if s.Repository == nil || t == nil {
		return taskapp.ErrUnavailable
	}
	return s.Repository.SaveTaskCompletionWithRegistration(t, expected, results, register)
}
