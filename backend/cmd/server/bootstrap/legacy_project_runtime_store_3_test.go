package bootstrap

import (
	"yingce/backend/internal/model"
)

func (a projectTestStore) ActiveTaskCountForProjectIDs(userID string, projectIDs []string) (int64, error) {
	v0, err := a.repo.ActiveTaskCountForProjectIDs(userID, projectIDs)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) SuccessfulWorkflowTasksForProject(userID string, projectID string) ([]model.Task, error) {
	v0, err := a.repo.SuccessfulWorkflowTasksForProject(userID, projectID)
	return v0, projectTestStoreError(err)
}
