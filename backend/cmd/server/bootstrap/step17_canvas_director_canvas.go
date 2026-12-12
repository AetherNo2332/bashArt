package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/repository"
)

func newStep17CanvasDirectorCanvas(tx *repository.Repository, documents canvasapp.AgentDocumentPort, documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)) (runops.DirectorCanvas, error) {
	return runops.NewDirectorCanvas(tx, documents, documentsForStore, step17MediaCharacterHost{})
}
