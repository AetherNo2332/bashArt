package bootstrap

import (
	"yingce/backend/internal/model"
)

func (a step15ProjectStore) ActiveTaskCountForProjectIDs(userID string, projectIDs []string) (int64, error) {
	v0, err := a.repo.ActiveTaskCountForProjectIDs(userID, projectIDs)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) SuccessfulWorkflowTasksForProject(userID string, projectID string) ([]model.Task, error) {
	v0, err := a.repo.SuccessfulWorkflowTasksForProject(userID, projectID)
	return v0, step15ProjectStoreError(err)
}
