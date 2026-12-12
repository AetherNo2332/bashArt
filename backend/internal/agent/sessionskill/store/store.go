// Package store binds the session skill ports to the repository. Selection,
// pinning and freezing rules stay in the parent package.
package store

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Store struct{ repo *repository.Repository }

var _ sessionskill.Store = (*Store)(nil)

// New binds the session skill store to the repository it reads through.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

func (s *Store) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func (s *Store) EnabledAgentSkillDefaults() ([]model.AgentSkillDefault, error) {
	return s.repo.EnabledAgentSkillDefaults()
}

func (s *Store) SkillVersion(id string) (*model.SkillVersion, error) {
	return s.repo.SkillVersion(id)
}

func (s *Store) Skill(id string) (*model.Skill, error) { return s.repo.Skill(id) }

func (s *Store) SkillFiles(id string) ([]model.SkillFile, error) {
	return s.repo.SkillFiles(id)
}

func (s *Store) AgentConversationSkills(id string) ([]model.AgentConversationSkill, error) {
	return s.repo.AgentConversationSkills(id)
}
