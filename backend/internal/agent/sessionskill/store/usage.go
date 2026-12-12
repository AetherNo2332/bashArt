package store

import (
	"encoding/json"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/repository"
)

type UsageStore struct{ repo *repository.Repository }

var _ sessionskill.UsageStore = (*UsageStore)(nil)

// NewUsage binds the skill usage receipt store to the repository.
func NewUsage(repo *repository.Repository) *UsageStore { return &UsageStore{repo: repo} }

func (s *UsageStore) RecentSkillEvents(userID string, limit int) ([]json.RawMessage, error) {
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
