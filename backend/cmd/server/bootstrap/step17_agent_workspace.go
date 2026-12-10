package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17AgentWorkspaceStore struct{ repo *repository.Repository }

var _ agentworkspace.Store = (*step17AgentWorkspaceStore)(nil)

func newStep17AgentWorkspace(repo *repository.Repository) (*agentworkspace.Service, error) {
	if repo == nil {
		return nil, agentworkspace.ErrUnavailable
	}
	return agentworkspace.NewService(&step17AgentWorkspaceStore{repo: repo}), nil
}
func (s *step17AgentWorkspaceStore) RequireWorkspaceOwner(userID, canvasID string) error {
	_, err := s.repo.CanvasProjectForUser(userID, canvasID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step17Classify(agentworkspace.ErrNotFound, err)
	}
	return err
}
func (s *step17AgentWorkspaceStore) AgentWorkspaceSnapshot(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	return s.repo.AgentWorkspaceSnapshot(userID, canvasID)
}
func (s *step17AgentWorkspaceStore) UpdateWorkspace(userID, canvasID string, revision int64, text, hash string) error {
	_, err := s.repo.UpdateAgentWorkspace(userID, canvasID, revision, text, hash)
	return err
}
func (s *step17AgentWorkspaceStore) AgentSharedPreferences(userID string) (model.AgentSharedPreferences, error) {
	row, err := s.repo.AgentSharedPreferences(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = step17Classify(agentworkspace.ErrNotFound, err)
	}
	return row, err
}
func (s *step17AgentWorkspaceStore) SaveAgentSharedPreferences(userID string, prefs model.AgentSharedPreferences) (model.AgentSharedPreferences, error) {
	row, err := s.repo.SaveAgentSharedPreferences(userID, prefs)
	if errors.Is(err, repository.ErrTaskStateConflict) {
		err = step17Classify(agentworkspace.ErrPreferencesConflict, err)
	}
	return row, err
}
