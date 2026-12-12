package agentadapter

import (
	agentpresence "yingce/backend/internal/agent/sessionpresence"
	"yingce/backend/internal/canvas"
)

// SessionPresence 把 Agent 工具活动映射到画布实时频道。它只负责协议转换，
// userID/canvasID 的授权仍由运行归属方提供；nil hub 与 nil 值都按静默丢弃处理。
type SessionPresence struct{ hub *canvas.RealtimeHub }

var _ agentpresence.Publisher = (*SessionPresence)(nil)

func NewSessionPresence(hub *canvas.RealtimeHub) *SessionPresence {
	return &SessionPresence{hub: hub}
}

func (p *SessionPresence) PublishPresence(userID, canvasID string, presence agentpresence.Presence) {
	if p == nil || p.hub == nil {
		return
	}
	p.hub.AgentPresence(userID, canvasID, canvas.AgentPresence{
		RunID:   presence.RunID,
		NodeIDs: presence.NodeIDs,
		Phase:   presence.Phase,
	})
}
