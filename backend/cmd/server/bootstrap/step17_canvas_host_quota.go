package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/repository"
)

func (h *step17CanvasHost) structuredWriteQuota(tx *repository.Repository, ownerID, kind string, countDelta, deltaBytes int64) error {
	if h == nil || h.repo == nil {
		return canvasapp.ErrUnavailable
	}
	return runops.StructuredWriteQuota(tx, ownerID, kind, countDelta, deltaBytes)
}
