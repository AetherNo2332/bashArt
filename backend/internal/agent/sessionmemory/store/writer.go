package store

import (
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/agentmemory/document"
)

// Writer 是 sessionmemory.Writer 的持久化适配器。Scoped 由统一基础能力注入，
// 必须先校验冻结的隔离上下文与业务归属，再执行 scope-memory CAS 写入。
type Writer struct {
	Document *document.Service
	Scoped   func(sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)
}

var _ sessionmemory.Writer = (*Writer)(nil)

func (w *Writer) WriteMemory(req sessionmemory.WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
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
