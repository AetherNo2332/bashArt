package sessionmemory

import (
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/kernel"
)

// ScopeWriter checks live isolated-context and business ownership before a
// scoped write; a missing scoped capability never falls back to user memory.
type ScopeWriter interface {
	RequireIsolatedMemory() error
	ScopeMemorySource() string
	RequireBusinessOwner() error
	WriteScopeMemory(WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)
}
type UserWriter interface {
	AgentWrite(userID, runID, callID string, operations []document.Operation, reason string) (document.WriteOutcome, *document.CapacityDetail, error)
}
type AuthorizedWriter struct {
	User   UserWriter
	Scope  ScopeWriter
	Scoped bool
}

func (w AuthorizedWriter) WriteMemory(req WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
	if !w.Scoped {
		if unavailable(w.User) {
			return document.WriteOutcome{}, nil, ErrUnavailable
		}
		return w.User.AgentWrite(req.UserID, req.RunID, req.CallID, req.Operations, req.Reason)
	}
	if unavailable(w.Scope) {
		return document.WriteOutcome{}, nil, ErrUnavailable
	}
	if err := w.Scope.RequireIsolatedMemory(); err != nil {
		return document.WriteOutcome{}, nil, err
	}
	if w.Scope.ScopeMemorySource() != "scope" {
		return document.WriteOutcome{}, nil, kernel.BadAuthRequest("本轮未启用业务记忆")
	}
	if err := w.Scope.RequireBusinessOwner(); err != nil {
		return document.WriteOutcome{}, nil, err
	}
	return w.Scope.WriteScopeMemory(req)
}
