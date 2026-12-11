package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

func newStep17CanvasMediaLibrary(repo *repository.Repository, svc *Host) (runops.MediaLibrary, error) {
	if repo == nil || svc == nil || svc.AgentCanvasDocumentPortForStore == nil || svc.ProjectWriterForStore == nil {
		return nil, runops.ErrUnavailable
	}
	return runops.NewMediaLibraryHost(repo, svc.AgentCanvasDocumentPortForStore, svc.ProjectWriterForStore, step17MediaCharacterHost{})
}
