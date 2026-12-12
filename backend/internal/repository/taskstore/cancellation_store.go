package taskstore

import (
	"errors"

	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// ProviderCancellationStore adapts one repository handle to the task
// application's provider-cancellation port. The handle may be root or
// transaction scoped; callers own that choice.
type ProviderCancellationStore struct{ *repository.Repository }

var _ taskapp.CancellationStore = ProviderCancellationStore{}

// NewProviderCancellationStore returns a cancellation store over repo, which
// must be non-nil.
func NewProviderCancellationStore(repo *repository.Repository) ProviderCancellationStore {
	return ProviderCancellationStore{Repository: repo}
}

// CancellationConflict reports the exact provider-cancellation claim conflict;
// reconciliation treats it as already claimed and keeps polling.
func (s ProviderCancellationStore) CancellationConflict(err error) bool {
	return errors.Is(err, repository.ErrTaskProviderCancellationConflict)
}
