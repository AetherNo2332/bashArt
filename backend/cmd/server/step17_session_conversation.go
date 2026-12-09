package main

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/profiles"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17SessionConversationStore struct{ repo *repository.Repository }

type step17SessionConversationHost struct{ svc *service.Service }

func (h *step17SessionConversationHost) ConversationBinding(userID string, selector agentruntime.AgentConversationSelector) (model.AgentConversationBinding, error) {
	return h.svc.ResolveAgentConversationBinding(userID, selector)
}
func (h *step17SessionConversationHost) PublicScope(scope agentruntime.BusinessScope) agentruntime.BusinessScope {
	return platform.PublicAgentBusinessScope(scope)
}
func (h *step17SessionConversationHost) RunJSON(userID, id string) (json.RawMessage, error) {
	view, err := h.svc.CloudAgentRun(userID, id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(view)
}
func newStep17SessionHistory(repo *repository.Repository, svc *service.Service) (*sessionconversation.History, error) {
	if repo == nil || svc == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	host := &step17SessionConversationHost{svc: svc}
	return &sessionconversation.History{Store: &step17SessionConversationStore{repo: repo}, Binding: host, Reader: host, ContextVersion: profiles.ContextContractVersion, Family: &step17SessionFamilyStore{repo: repo}}, nil
}

var _ sessionconversation.HistoryStore = (*step17SessionConversationStore)(nil)

func step17SessionCursor(cursor *sessionconversation.Cursor) *repository.CloudAgentHistoryCursor {
	if cursor == nil {
		return nil
	}
	return &repository.CloudAgentHistoryCursor{CreatedAt: cursor.CreatedAt, ID: cursor.ID}
}

func (s *step17SessionConversationStore) Conversations(userID string, cursor *sessionconversation.Cursor, limit int, binding model.AgentConversationBinding) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversations(userID, "", step17SessionCursor(cursor), limit, binding)
}

func (s *step17SessionConversationStore) Runs(userID, conversationID string, cursor *sessionconversation.Cursor, limit int) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationRuns(userID, conversationID, step17SessionCursor(cursor), limit)
}

func (s *step17SessionConversationStore) QueueSummaries(userID string, ids []string) ([]sessionconversation.QueueSummary, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	rows, err := s.repo.AgentMessageQueueSummaries(userID, ids)
	if err != nil {
		return nil, err
	}
	result := make([]sessionconversation.QueueSummary, 0, len(rows))
	for id, row := range rows {
		result = append(result, sessionconversation.QueueSummary{ConversationID: id, Revision: row.Revision, QueuedCount: row.QueuedCount, Paused: row.Paused})
	}
	return result, nil
}

func (s *step17SessionConversationStore) Target(userID, id string, conversation bool) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	var row *model.CloudAgentExecution
	var err error
	if conversation {
		row, err = s.repo.LatestAgentConversationRun(userID, id)
	} else {
		row, err = s.repo.CloudAgentControlRow(userID, id)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 会话或运行不存在")
	}
	return row, err
}

func (s *step17SessionConversationStore) Exists(userID, conversationID string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationExists(userID, conversationID)
}

func (s *step17SessionConversationStore) Archive(userID, conversationID string) error {
	if s == nil || s.repo == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.repo.ArchiveCloudAgentConversation(userID, conversationID)
}

// Family directory and queue reads use the same owner-scoped repository.
type step17SessionFamilyStore struct{ repo *repository.Repository }

func (s *step17SessionFamilyStore) Run(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, id)
}
func (s *step17SessionFamilyStore) Directory(userID, canvasID string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversations(userID, canvasID, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyRuns(userID, id string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversationRuns(userID, id, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyEvents(userID, id string) ([]sessionconversation.FamilyEvent, error) {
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
func (s *step17SessionFamilyStore) Latest(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.LatestAgentConversationRun(userID, id)
}
func (s *step17SessionFamilyStore) MessageByKey(userID, key string) (*model.AgentQueuedMessage, error) {
	return s.repo.AgentMessageByKey(userID, key)
}
func (s *step17SessionFamilyStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
