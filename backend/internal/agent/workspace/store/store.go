// Package store binds the Agent workspace capability to the repository and
// canvas ownership checks. Preference rules stay in the parent package.
package store

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/porterror"
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Store struct{ repo *repository.Repository }

var _ agentworkspace.Store = (*Store)(nil)

func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

// NewService assembles the workspace capability over one repository.
func NewService(repo *repository.Repository) (*agentworkspace.Service, error) {
	if repo == nil {
		return nil, agentworkspace.ErrUnavailable
	}
	return agentworkspace.NewService(New(repo)), nil
}

func (s *Store) RequireWorkspaceOwner(userID, canvasID string) error {
	_, err := s.repo.CanvasProjectForUser(userID, canvasID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return porterror.Classify(agentworkspace.ErrNotFound, err)
	}
	return err
}

func (s *Store) AgentWorkspaceSnapshot(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	return s.repo.AgentWorkspaceSnapshot(userID, canvasID)
}

func (s *Store) UpdateWorkspace(userID, canvasID string, revision int64, text, hash string) error {
	_, err := s.repo.UpdateAgentWorkspace(userID, canvasID, revision, text, hash)
	return err
}

func (s *Store) AgentSharedPreferences(userID string) (model.AgentSharedPreferences, error) {
	row, err := s.repo.AgentSharedPreferences(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = porterror.Classify(agentworkspace.ErrNotFound, err)
	}
	return row, err
}

func (s *Store) SaveAgentSharedPreferences(userID string, prefs model.AgentSharedPreferences) (model.AgentSharedPreferences, error) {
	row, err := s.repo.SaveAgentSharedPreferences(userID, prefs)
	if errors.Is(err, repository.ErrTaskStateConflict) {
		err = porterror.Classify(agentworkspace.ErrPreferencesConflict, err)
	}
	return row, err
}
