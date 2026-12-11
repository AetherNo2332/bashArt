package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
)

func newStep17StoryboardAdapter(svc *Host) (*storyboardagent.Adapter, error) {
	if svc == nil {
		return nil, canvasruntime.ErrStoryboardHostUnavailable
	}
	return canvasruntime.NewStoryboardAdapter(canvasruntime.NewStoryboardDocumentHost(svc.AgentCanvasDocumentPortForStore, step17MediaCharacterHost{}))
}
