package store

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Family implements sessionconversation.FamilyStore. Directory and queue reads
// use the same owner-scoped repository.
type Family struct{ repo *repository.Repository }

var _ sessionconversation.FamilyStore = (*Family)(nil)

// NewFamily binds the conversation family port to its repository.
func NewFamily(repo *repository.Repository) *Family { return &Family{repo: repo} }

func (s *Family) Run(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, id)
}
func (s *Family) Directory(userID, canvasID string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversations(userID, canvasID, nil, sessionconversation.DirectoryLimit)
}
func (s *Family) FamilyRuns(userID, id string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversationRuns(userID, id, nil, sessionconversation.DirectoryLimit)
}
func (s *Family) FamilyEvents(userID, id string) ([]sessionconversation.FamilyEvent, error) {
	rows, err := s.repo.CloudAgentEventRecords(userID, id, 0, sessionconversation.EventLimit)
	if err != nil {
		return nil, err
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(rows))
	for _, row := range rows {
		event := sessionevent.FromRecord(row)
		var payload sessionconversation.FamilyPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return nil, err
		}
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: payload, CreatedAt: event.CreatedAt})
	}
	return events, nil
}
func (s *Family) Latest(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.LatestAgentConversationRun(userID, id)
}
func (s *Family) MessageByKey(userID, key string) (*model.AgentQueuedMessage, error) {
	return s.repo.AgentMessageByKey(userID, key)
}
func (s *Family) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
