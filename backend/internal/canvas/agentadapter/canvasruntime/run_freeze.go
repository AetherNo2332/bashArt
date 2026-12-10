package canvasruntime

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// FreezeRunAnchor owns the canvas-specific inherited anchor decision.
func FreezeRunAnchor(repo *repository.Repository, userID string, canvas *model.CanvasProject, prompt string, inherited CreativeAnchor, projection AnchorObservationHost) (CreativeAnchor, error) {
	if canvas == nil {
		return inherited, nil
	}
	var previous *CreativeAnchor
	if inherited.Version > 0 {
		previous = &inherited
	}
	return CreativeAnchorForCanvas(repo, userID, canvas, prompt, previous, projection)
}

func FreezeRunSummary(repo *repository.Repository, canvas *model.CanvasProject, contextScope, focus []string) (string, error) {
	if len(contextScope) == 0 {
		return "", nil
	}
	return CloudAgentCanvasSummaryForRepo(repo, canvas, focus...)
}
