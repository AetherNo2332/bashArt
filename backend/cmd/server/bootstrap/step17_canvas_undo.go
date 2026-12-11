package bootstrap

import (
	"encoding/json"
	"sync"

	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func newStep17CanvasUndo(repo *repository.Repository, storage sync.Locker, documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error), finish func(*model.CloudAgentExecution, json.RawMessage) error) runops.UndoOperation {
	return runops.NewUndoOperation(repo, storage, documents, finish)
}
