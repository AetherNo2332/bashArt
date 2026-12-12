// Package store binds the Agent principal ports to the repository. Principal
// minting and lease validation stay in the parent package.
package store

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Store struct{ repo *repository.Repository }

var _ sessionprincipal.Store = (*Store)(nil)

// New binds the principal store to the repository it reads through.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

func (s *Store) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func (s *Store) User(id string) (*model.User, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.User(id)
}

func (s *Store) CloudAgent(userID, runID string) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.CloudAgent(userID, runID)
}

func (s *Store) CloudAgentPiLease(userID, conversationID string) (*model.CloudAgentPiSession, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.CloudAgentPiLease(userID, conversationID)
}
