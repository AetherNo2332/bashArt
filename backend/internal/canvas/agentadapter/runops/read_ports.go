package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
)

type ScopedTaskRead struct {
	UserID, ScopeType, ScopeID string
	Isolated                   bool
	Call                       canvasruntime.Call
}

// BusinessReadPort is bound to the caller's store by the composition root.
// Run-scope authorization is supplied separately; no business owner enters agent.
type BusinessReadPort interface {
	ReadTask(ScopedTaskRead, func(*model.CloudAgentExecution) (Scope, error)) (json.RawMessage, error)
	ReadBatchTable(userID, canvasID, arguments string) (json.RawMessage, error)
	ReadMediaVersions(userID, runID, canvasID string, args CanvasStateReadArgs) (json.RawMessage, error)
	ListShortplayAssets(userID, canvasID, arguments string) (json.RawMessage, error)
	PlanShortplayAsset(userID, canvasID, arguments string) (agentadapter.MutationPreview, error)
	ApplyShortplayAsset(userID, canvasID, arguments string) (json.RawMessage, error)
}
