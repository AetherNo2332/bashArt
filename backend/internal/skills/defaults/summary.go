package defaults

import (
	"strings"
	"yingce/backend/internal/kernel"
)

type AgentSkillDefaultsSummary struct {
	Count  int                             `json:"count"`
	Skills []AgentSkillDefaultsSummaryItem `json:"skills"`
}

type AgentSkillDefaultsSummaryItem struct {
	SkillID   string `json:"skillId"`
	SkillName string `json:"skillName"`
}

func (s *Service) AgentSkillDefaultsForUser(userID string) (*AgentSkillDefaultsSummary, error) {
	return s.AgentSkillDefaultsForBusiness(userID, "canvas", "")
}

func (s *Service) AgentSkillDefaultsForBusiness(userID, businessType, definitionID string) (*AgentSkillDefaultsSummary, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.BadAuthRequest("用户 ID 不能为空")
	}
	selected, err := s.deps.SelectedSkills(kernel.FirstNonEmpty(businessType, "canvas"), definitionID)
	if err != nil {
		return nil, err
	}
	view := &AgentSkillDefaultsSummary{Skills: make([]AgentSkillDefaultsSummaryItem, 0, len(selected))}
	for _, item := range selected {
		skill, err := s.repo.Skill(item.SkillID)
		if err != nil {
			return nil, err
		}
		view.Skills = append(view.Skills, AgentSkillDefaultsSummaryItem{SkillID: item.SkillID, SkillName: skill.Name})
	}
	view.Count = len(view.Skills)
	return view, nil
}
