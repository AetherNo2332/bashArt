package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17SessionPrincipalStore struct{ repo *repository.Repository }

var _ sessionprincipal.Store = (*step17SessionPrincipalStore)(nil)

func (s *step17SessionPrincipalStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
func (s *step17SessionPrincipalStore) User(id string) (*model.User, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.User(id)
}
func (s *step17SessionPrincipalStore) CloudAgent(userID, runID string) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.CloudAgent(userID, runID)
}
func (s *step17SessionPrincipalStore) CloudAgentPiLease(userID, conversationID string) (*model.CloudAgentPiSession, error) {
	if s == nil || s.repo == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.repo.CloudAgentPiLease(userID, conversationID)
}
