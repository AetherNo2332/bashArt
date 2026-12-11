package taskstore

import (
	"yingce/backend/internal/repository"
)

// AttemptStore adapts the provider-attempt log read needed when a terminal
// failure has no visible call log yet. The handle may be root or transaction
// scoped; callers own that choice.
type AttemptStore struct{ *repository.Repository }

// NewAttemptStore returns an attempt store over repo, which must be non-nil.
func NewAttemptStore(repo *repository.Repository) AttemptStore {
	return AttemptStore{Repository: repo}
}

func (s AttemptStore) HasVisibleFailedAPICallLogForTask(taskID string) (bool, error) {
	return s.Repository.HasVisibleFailedAPICallLogForTask(taskID)
}
