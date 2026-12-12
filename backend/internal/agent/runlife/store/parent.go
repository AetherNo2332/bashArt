package store

import (
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// ParentSupersede resolves the legacy "may this parent be archived and
// replaced?" policy without carrying Host state. It keeps the historical
// best-effort semantics: every read or decode failure means "not superseded".
type ParentSupersede[T any] struct {
	Repo         *repository.Repository
	Decode       func(*model.CloudAgentExecution) (T, error)
	PolicyValid  func(T) bool
	ActiveTaskID func(T) string
	TaskActive   func(model.TaskStatus) bool
}

func (p ParentSupersede[T]) CanSupersede(userID, parentID string) bool {
	if p.Repo == nil || p.Decode == nil || p.PolicyValid == nil || p.ActiveTaskID == nil || p.TaskActive == nil {
		return false
	}
	execution, err := p.Repo.CloudAgent(userID, parentID)
	if err != nil {
		return false
	}
	state, err := p.Decode(execution)
	if err != nil {
		return false
	}
	if p.PolicyValid(state) {
		return false
	}
	activeID := strings.TrimSpace(p.ActiveTaskID(state))
	if activeID == "" {
		return true
	}
	task, err := p.Repo.TaskForUser(userID, activeID)
	if err != nil {
		return true
	}
	return !p.TaskActive(task.Status)
}
