package pi

import (
	"context"
	"encoding/json"

	agent "yingce/backend/internal/agent"
)

// Session 是一份 Pi 会话的可持久化投影：Header 与 Entries 保持不透明，
// 由持久化适配器原样保存，不由运行时重写节点内容。
type Session struct {
	Scope        agent.Scope
	Revision     int64
	ActiveLeafID string
	Header       json.RawMessage
	Entries      []json.RawMessage
}

// SessionStore 是 Pi 会话持久化端口。实现留在 repository/组合根适配器；
// 返回错误必须由调用方 fail closed，不得把空会话当成"没有历史"继续运行。
type SessionStore interface {
	LoadSession(ctx context.Context, scope agent.Scope) (Session, error)
	SaveSession(ctx context.Context, session Session) error
}
