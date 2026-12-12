package taskstore

import (
	"context"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// WorkerStore adapts one repository handle to the task worker's claim and lease
// persistence. The handle may be root or transaction scoped; callers own that
// choice. Every other worker store method is promoted from the same handle so
// the worker keeps one authoritative repository.
type WorkerStore struct{ *repository.Repository }

var _ taskapp.WorkerStore = WorkerStore{}

// NewWorkerStore returns a worker store over repo, which must be non-nil.
func NewWorkerStore(repo *repository.Repository) WorkerStore {
	return WorkerStore{Repository: repo}
}

func (s WorkerStore) ClaimNextTask(ctx context.Context, owner string, lease time.Duration) (*model.Task, error) {
	return s.Repository.WithContext(ctx).ClaimNextTask(owner, lease)
}

func (s WorkerStore) RenewTaskLease(ctx context.Context, id, owner string, lease time.Duration) error {
	return s.Repository.WithContext(ctx).RenewTaskLease(id, owner, lease)
}
