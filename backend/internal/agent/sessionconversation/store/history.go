// Package store binds the session conversation history and family ports to the
// repository. Page shaping, binding checks and family rules stay in the parent
// package.
package store

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// History implements sessionconversation.HistoryStore over the owner-scoped
// repository.
type History struct{ repo *repository.Repository }

var _ sessionconversation.HistoryStore = (*History)(nil)

// NewHistory binds the conversation history port to its repository.
func NewHistory(repo *repository.Repository) *History { return &History{repo: repo} }

func historyCursor(cursor *sessionconversation.Cursor) *repository.CloudAgentHistoryCursor {
	if cursor == nil {
		return nil
	}
	return &repository.CloudAgentHistoryCursor{CreatedAt: cursor.CreatedAt, ID: cursor.ID}
}

func (s *History) Conversations(userID string, cursor *sessionconversation.Cursor, limit int, binding model.AgentConversationBinding) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversations(userID, "", historyCursor(cursor), limit, binding)
}

func (s *History) Runs(userID, conversationID string, cursor *sessionconversation.Cursor, limit int) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationRuns(userID, conversationID, historyCursor(cursor), limit)
}

func (s *History) QueueSummaries(userID string, ids []string) ([]sessionconversation.QueueSummary, error) {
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

func (s *History) Target(userID, id string, conversation bool) (*model.CloudAgentExecution, error) {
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

func (s *History) Exists(userID, conversationID string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationExists(userID, conversationID)
}

func (s *History) Archive(userID, conversationID string) error {
	if s == nil || s.repo == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.repo.ArchiveCloudAgentConversation(userID, conversationID)
}
