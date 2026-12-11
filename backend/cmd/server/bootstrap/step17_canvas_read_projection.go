package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

// Canvas revision lookups are owned by runops; this constructor keeps the
// existing bootstrap binding name and transaction scope.
func newStep17CanvasReadRevision(repo *repository.Repository) (runops.CanvasRevisionReader, error) {
	return runops.NewCanvasRevision(repo)
}
