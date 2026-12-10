package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills/defaults"
)

type step17SessionUsageStore struct{ repo *repository.Repository }

var _ sessionskill.UsageStore = (*step17SessionUsageStore)(nil)

func (s *step17SessionUsageStore) RecentSkillEvents(userID string, limit int) ([]json.RawMessage, error) {
	if s == nil || s.repo == nil {
		return nil, sessionskill.ErrUnavailable
	}
	rows, err := s.repo.RecentCloudAgentEventsForUser(userID, limit)
	if err != nil {
		return nil, err
	}
	result := make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		result = append(result, json.RawMessage(row.EventJSON))
	}
	return result, nil
}

const cloudAgentSkillUsageTopCards = sessionskill.UsageTopCards

type CloudAgentSkillUsage = sessionskill.Usage

func (s *Host) CloudAgentSkillUsage(userID string) (*CloudAgentSkillUsage, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return sessionskill.ReadUsage(s.AgentSessionSkills.Usage, userID)
}
func cloudAgentSkillUsageFromEvents(events []cloudAgentEvent) *CloudAgentSkillUsage {
	projected := make([]sessionskill.UsageEvent, 0, len(events))
	for _, event := range events {
		raw, _ := json.Marshal(event.Payload)
		projected = append(projected, sessionskill.UsageEvent{RunID: event.RunID, Type: event.Type, Payload: raw})
	}
	return sessionskill.UsageFromEvents(projected)
}

func (s *Host) AdminDefaultSkillIndexBytes(id, name, description string) int64 {
	return nativeSkillIndexContextBytes(cloudAgentSkill{ID: id, Name: name, Description: description})
}

func (s *Host) AdminSelectedDefaultSkills(business, definitionID string) ([]defaults.SelectedSkill, error) {
	definition, err := s.ResolveAgentDefinition(kernel.FirstNonEmpty(business, "canvas"), definitionID)
	if err != nil {
		return nil, err
	}
	selected, err := s.agentDefinitionDefaultSkills(definition)
	if err != nil {
		return nil, err
	}
	result := make([]defaults.SelectedSkill, 0, len(selected))
	for _, item := range selected {
		result = append(result, defaults.SelectedSkill{SkillID: item.SkillID})
	}
	return result, nil
}
