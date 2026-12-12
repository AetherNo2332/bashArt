package scopememory

import (
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/kernel"

	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/agentmemory"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/model"
)

func (s *Service) Load(scope Scope) (model.AgentScopeMemory, []model.AgentMemoryEntry, error) {
	if err := s.Ready(scope); err != nil {
		return model.AgentScopeMemory{}, nil, err
	}
	row, err := s.store.AgentScopeMemory(scope.memoryKey())
	if errors.Is(err, ErrNotFound) {
		return row, nil, nil
	}
	if err != nil {
		return row, nil, err
	}
	entries, err := document.DocumentEntries(&model.AgentMemoryDocument{EntriesJSON: row.EntriesJSON})
	return row, entries, err
}

func (s *Service) Freeze(scope Scope) (Snapshot, error) {
	row, entries, err := s.Load(scope)
	if err != nil {
		return Snapshot{}, err
	}
	mode := model.AgentMemoryDocumentModeAuto
	return Snapshot{
		Source: "scope", Mode: mode, Revision: row.Revision,
		Text: document.SnapshotText(mode, document.DefaultCapacity, entries, false),
	}, nil
}

func (s *Service) Write(scope Scope, runID, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	if err := agentworkspace.ValidateMemoryCall(runID, callID); err != nil {
		return document.WriteOutcome{}, nil, kernel.BadAuthRequest("缺少记忆修改调用标识")
	}
	for attempt := 0; attempt < document.WriteAttempts; attempt++ {
		outcome, detail, err := s.TryWrite(scope, runID, callID, ops, reason)
		if !errors.Is(err, ErrConflict) {
			return outcome, detail, err
		}
	}
	return document.WriteOutcome{}, nil, kernel.NewAppError(409, "业务记忆已变化，请重试")
}

func (s *Service) TryWrite(scope Scope, runID, callID string, ops []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error) {
	if err := s.Ready(scope); err != nil {
		return document.WriteOutcome{}, nil, err
	}
	prior, err := s.store.AgentScopeMemoryWrite(scope.memoryKey(), runID, callID)
	if err == nil {
		var outcome document.WriteOutcome
		err = json.Unmarshal([]byte(prior.OutcomeJSON), &outcome)
		return outcome, nil, err
	}
	if !errors.Is(err, ErrNotFound) {
		return document.WriteOutcome{}, nil, err
	}
	row, entries, err := s.Load(scope)
	if err != nil {
		return document.WriteOutcome{}, nil, err
	}
	edit, err := document.ApplyOperations(entries, agentmemory.NextSeq(row.NextEntrySeq, entries), ops, document.DefaultCapacity, time.Now(), model.AgentMemoryActorAgent, runID)
	if err != nil {
		var capErr *document.CapacityError
		if errors.As(err, &capErr) {
			return document.WriteOutcome{}, document.CapacityDetailFor(entries, capErr), err
		}
		return document.WriteOutcome{}, nil, err
	}
	outcome := document.WriteOutcome{
		Status: document.OutcomeUnchanged, CharCount: agentmemory.CharCount(edit.Entries),
		Capacity: document.DefaultCapacity, Duplicates: edit.Duplicates, Changes: edit.Changes,
	}
	if len(edit.Changes) > 0 {
		outcome.Status = document.OutcomeApplied
		outcome.Summary = document.Summary(edit.Changes, reason)
	}
	row.EntriesJSON, err = document.EntriesJSON(edit.Entries)
	if err != nil {
		return document.WriteOutcome{}, nil, err
	}
	row.NextEntrySeq = edit.NextSeq
	row.Revision++
	raw, err := json.Marshal(outcome)
	if err != nil {
		return document.WriteOutcome{}, nil, err
	}
	write := model.AgentScopeMemoryWrite{AgentScopeMemoryKey: scope.memoryKey(), RunID: runID, CallID: callID, OutcomeJSON: string(raw)}
	return outcome, nil, s.store.SaveAgentScopeMemory(row, write)
}

var ErrUnavailable = errors.New("Agent scope memory unavailable")
var ErrNotFound = errors.New("Agent scope memory not found")
var ErrConflict = errors.New("Agent scope memory conflict")

type Scope struct {
	UserID string
	Type   string
	ID     string
}

func (s Scope) memoryKey() model.AgentScopeMemoryKey {
	return model.AgentScopeMemoryKey{UserID: s.UserID, ScopeType: s.Type, ScopeID: s.ID}
}

type Snapshot struct {
	Source   string `json:"source,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	Text     string `json:"text,omitempty"`
}
type Store interface {
	AgentScopeMemory(model.AgentScopeMemoryKey) (model.AgentScopeMemory, error)
	AgentScopeMemoryWrite(model.AgentScopeMemoryKey, string, string) (model.AgentScopeMemoryWrite, error)
	SaveAgentScopeMemory(model.AgentScopeMemory, model.AgentScopeMemoryWrite) error
}
type Service struct{ store Store }

func New(store Store) *Service { return &Service{store: store} }
func (s *Service) Ready(scope Scope) error {
	if s == nil || nilMemoryPort(s.store) {
		return ErrUnavailable
	}
	return (agentworkspace.Scope{OwnerID: scope.UserID, BusinessType: scope.Type, BusinessID: scope.ID}).Validate()
}
