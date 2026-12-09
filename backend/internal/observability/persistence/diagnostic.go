package persistence

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/repository"
)

type Store struct{ Repository *repository.Repository }

var _ observability.DiagnosticStore = Store{}

func (s Store) TaskContextForUser(userID, taskID string) (observability.DiagnosticTaskContext, error) {
	task, err := s.Repository.TaskForUser(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return observability.DiagnosticTaskContext{}, observability.ErrDiagnosticTaskNotFound
	}
	if err != nil {
		return observability.DiagnosticTaskContext{}, err
	}
	return observability.DiagnosticTaskContext{ProjectID: task.ProjectID}, nil
}
func (s Store) DiagnosticTasks(f observability.DiagnosticFilter) ([]model.Task, error) {
	return s.Repository.DiagnosticTasks(f.UserID, f.From, f.To, f.TaskID, f.ProjectID)
}
func (s Store) DiagnosticTaskLogs(f observability.DiagnosticFilter) ([]model.TaskLog, error) {
	return s.Repository.DiagnosticTaskLogs(f.UserID, f.From, f.To, f.TaskID, f.ProjectID)
}
func (s Store) DiagnosticAPICallLogs(f observability.DiagnosticFilter) ([]model.ApiCallLog, error) {
	return s.Repository.DiagnosticAPICallLogs(f.UserID, f.From, f.To, f.TaskID, f.ProjectID)
}
