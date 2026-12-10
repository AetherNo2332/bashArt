package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/repository"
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
