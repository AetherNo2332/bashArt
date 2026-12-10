package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type step17SessionSkillStore struct{ repo *repository.Repository }

var _ sessionskill.Store = (*step17SessionSkillStore)(nil)
var _ sessionskill.Library = (*skills.Service)(nil)

func newStep17SessionSkill(repo *repository.Repository, library *skills.Service) (*sessionskill.Service, error) {
	if repo == nil || library == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return &sessionskill.Service{Store: &step17SessionSkillStore{repo: repo}, Library: library, Usage: &step17SessionUsageStore{repo: repo}}, nil
}

func (s *step17SessionSkillStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
func (s *step17SessionSkillStore) EnabledAgentSkillDefaults() ([]model.AgentSkillDefault, error) {
	return s.repo.EnabledAgentSkillDefaults()
}
func (s *step17SessionSkillStore) SkillVersion(id string) (*model.SkillVersion, error) {
	return s.repo.SkillVersion(id)
}
func (s *step17SessionSkillStore) Skill(id string) (*model.Skill, error) { return s.repo.Skill(id) }
func (s *step17SessionSkillStore) SkillFiles(id string) ([]model.SkillFile, error) {
	return s.repo.SkillFiles(id)
}
func (s *step17SessionSkillStore) AgentConversationSkills(id string) ([]model.AgentConversationSkill, error) {
	return s.repo.AgentConversationSkills(id)
}
