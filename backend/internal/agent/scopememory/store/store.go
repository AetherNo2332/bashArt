// Package store binds Agent scope memory to the repository. Selection and
// capacity rules stay in the parent capability package.
package store

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/porterror"
	"yingce/backend/internal/agent/scopememory"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Store struct{ repo *repository.Repository }

var _ scopememory.Store = (*Store)(nil)

func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

// NewService assembles the scope-memory capability over one repository.
func NewService(repo *repository.Repository) (*scopememory.Service, error) {
	if repo == nil {
		return nil, scopememory.ErrUnavailable
	}
	return scopememory.New(New(repo)), nil
}

func (s *Store) AgentScopeMemory(key model.AgentScopeMemoryKey) (model.AgentScopeMemory, error) {
	row, err := s.repo.AgentScopeMemory(key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = porterror.Classify(scopememory.ErrNotFound, err)
	}
	return row, err
}

func (s *Store) AgentScopeMemoryWrite(key model.AgentScopeMemoryKey, runID, callID string) (model.AgentScopeMemoryWrite, error) {
	row, err := s.repo.AgentScopeMemoryWrite(key, runID, callID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = porterror.Classify(scopememory.ErrNotFound, err)
	}
	return row, err
}

func (s *Store) SaveAgentScopeMemory(row model.AgentScopeMemory, write model.AgentScopeMemoryWrite) error {
	err := s.repo.SaveAgentScopeMemory(row, write)
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return porterror.Classify(scopememory.ErrConflict, err)
	}
	return err
}
