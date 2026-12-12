package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type step17CanvasDirectorReader struct{ repo *repository.Repository }

var _ runops.PendingDirectorReader = step17CanvasDirectorReader{}

func (h step17CanvasDirectorReader) PendingDirectorRuns(userID string, limit int) ([]runops.PendingDirectorRun, error) {
	return runops.PendingDirectorRuns(h.repo, userID, limit)
}
