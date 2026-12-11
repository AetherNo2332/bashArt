package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/readprojection"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

// Canvas state reads are owned by runops; the bootstrap constructor only binds
// the caller's transaction and node model view.
func newStep17CanvasStateRead(repo *repository.Repository, userID, canvasID string, models *canvasruntime.NodeModels) (runops.CanvasStatePort, error) {
	return runops.NewCanvasStateRead(repo, userID, canvasID, models, readprojection.Default())
}
