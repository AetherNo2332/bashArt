package store

import (
	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CreationReader adapts run-row reads for creation. The checkpoint state stays
// generic and is decoded by the caller's single codec, so the adapter never
// imports the bootstrap state shape.
type CreationReader[T any] struct {
	Repo   *repository.Repository
	Decode func(*model.CloudAgentExecution) (T, error)
}

// Row preserves the hydrated execution read used by parent inheritance and
// skill-mount validation.
func (r CreationReader[T]) Row(userID, runID string) (*model.CloudAgentExecution, error) {
	if r.Repo == nil {
		return nil, runlife.ErrUnavailable
	}
	return r.Repo.CloudAgent(userID, runID)
}

// State runs the caller's codec after the row read so decode errors keep their
// original ownership.
func (r CreationReader[T]) State(run *model.CloudAgentExecution) (T, error) {
	var state T
	if run == nil || r.Decode == nil {
		return state, runlife.ErrUnavailable
	}
	return r.Decode(run)
}

// ConversationID inherits the parent conversation and falls back to the parent
// id exactly like the legacy best-effort lookup.
func (r CreationReader[T]) ConversationID(userID, runID, parentID string) (string, error) {
	if parentID == "" {
		return runID, nil
	}
	if r.Repo == nil {
		return parentID, runlife.ErrUnavailable
	}
	parent, err := r.Repo.CloudAgent(userID, parentID)
	if err != nil {
		return parentID, err
	}
	if parent == nil {
		return parentID, runlife.ErrUnavailable
	}
	return kernel.FirstNonEmpty(parent.ConversationID, parentID), nil
}
