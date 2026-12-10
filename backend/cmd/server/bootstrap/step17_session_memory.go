package bootstrap

import (
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17SessionMemoryStore struct{ repo *repository.Repository }

var _ sessionmemory.AdminStore = (*step17SessionMemoryStore)(nil)
var _ sessionmemory.Writer = (*step17SessionMemoryWriter)(nil)

func (s *step17SessionMemoryStore) AdminAgentMemoryDocuments(userID string, limit int) ([]model.AgentMemoryDocument, error) {
	if s == nil || s.repo == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	return s.repo.AdminAgentMemoryDocuments(userID, limit)
}

func (s *step17SessionMemoryStore) MemoryUsers(ids []string) ([]sessionmemory.UserLabel, error) {
	if s == nil || s.repo == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	users, err := s.repo.UsersByIDs(ids)
	if err != nil {
		return nil, err
	}
	result := make([]sessionmemory.UserLabel, 0, len(users))
	for id, user := range users {
		result = append(result, sessionmemory.UserLabel{ID: id, Username: user.Username, DisplayName: user.DisplayName})
	}
	return result, nil
}

// Scoped is supplied by the unified foundation and must authorize the frozen
// isolated context and business owner before calling scope-memory CAS writes.
type step17SessionMemoryWriter struct {
	Document *document.Service
	Scoped   func(sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)
}

func (w *step17SessionMemoryWriter) WriteMemory(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
	if w == nil {
		return document.WriteOutcome{}, nil, sessionmemory.ErrUnavailable
	}
	if req.Scoped {
		if w.Scoped == nil {
			return document.WriteOutcome{}, nil, sessionmemory.ErrUnavailable
		}
		return w.Scoped(req)
	}
	if w.Document == nil {
		return document.WriteOutcome{}, nil, sessionmemory.ErrUnavailable
	}
	return w.Document.AgentWrite(req.UserID, req.RunID, req.CallID, req.Operations, req.Reason)
}
