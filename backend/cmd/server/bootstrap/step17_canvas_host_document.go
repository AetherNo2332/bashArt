package bootstrap

import (
	"context"

	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
)

func (h *step17CanvasHost) SaveDocument(ctx context.Context, input canvasapp.AgentDocumentWrite) (canvasapp.AgentDocumentSnapshot, error) {
	if h == nil || h.repo == nil || h.models == nil || ctx == nil {
		return canvasapp.AgentDocumentSnapshot{}, canvasapp.ErrUnavailable
	}
	return runops.SaveAgentDocument(h.repo, ctx, input, h.models)
}
