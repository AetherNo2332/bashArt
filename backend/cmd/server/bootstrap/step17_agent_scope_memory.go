package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/scopememory"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17AgentScopeMemoryStore struct{ repo *repository.Repository }

var _ scopememory.Store = (*step17AgentScopeMemoryStore)(nil)

func newStep17AgentScopeMemory(repo *repository.Repository) (*scopememory.Service, error) {
	if repo == nil {
		return nil, scopememory.ErrUnavailable
	}
	return scopememory.New(&step17AgentScopeMemoryStore{repo: repo}), nil
}
func (s *step17AgentScopeMemoryStore) AgentScopeMemory(key model.AgentScopeMemoryKey) (model.AgentScopeMemory, error) {
	row, err := s.repo.AgentScopeMemory(key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = step17Classify(scopememory.ErrNotFound, err)
	}
	return row, err
}
func (s *step17AgentScopeMemoryStore) AgentScopeMemoryWrite(key model.AgentScopeMemoryKey, runID, callID string) (model.AgentScopeMemoryWrite, error) {
	row, err := s.repo.AgentScopeMemoryWrite(key, runID, callID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = step17Classify(scopememory.ErrNotFound, err)
	}
	return row, err
}
func (s *step17AgentScopeMemoryStore) SaveAgentScopeMemory(row model.AgentScopeMemory, write model.AgentScopeMemoryWrite) error {
	err := s.repo.SaveAgentScopeMemory(row, write)
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return step17Classify(scopememory.ErrConflict, err)
	}
	return err
}
