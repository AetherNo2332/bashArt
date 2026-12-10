package bootstrap

import (
	"yingce/backend/internal/agent/sessionpresence"
	"yingce/backend/internal/canvas"
)

type step17SessionPresence struct{ hub *canvas.RealtimeHub }

func (p *step17SessionPresence) PublishPresence(userID, canvasID string, value sessionpresence.Presence) {
	if p == nil || p.hub == nil {
		return
	}
	p.hub.AgentPresence(userID, canvasID, canvas.AgentPresence{RunID: value.RunID, NodeIDs: value.NodeIDs, Phase: value.Phase})
}
