package runops

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// DirectorRunForExecution builds the queue-facing snapshot of one run. The
// checkpoint is the caller's encoded state and stays opaque here.
func DirectorRunForExecution(userID, runID, canvasID, status string, revision int64, checkpoint json.RawMessage) DirectorRun {
	return DirectorRun{UserID: userID, RunID: runID, CanvasID: canvasID, Status: status, Revision: revision, Checkpoint: checkpoint}
}

// StartExecutionDirectorPreview derives the stable request id from the emitted
// model batch and suspends the call in the director operation.
func StartExecutionDirectorPreview(op DirectorOperation, run DirectorRun, batchTaskID string, step int, call canvasruntime.Call, timeout time.Duration) error {
	requestID := DirectorRequestID(run.UserID, run.RunID, batchTaskID, step, call.ID)
	return StartDirectorOperation(op, run, call, requestID, timeout)
}

// AdvanceExecutionDirectorPreview handles only timeout expiry; a live preview
// remains suspended until the browser submits or the deadline passes.
func AdvanceExecutionDirectorPreview(op DirectorOperation, run DirectorRun, call canvasruntime.Call) error {
	return AdvanceDirectorOperation(op, run, call)
}

func DirectorPreviewPending(preview *canvasruntime.DirectorPreview, call canvasruntime.Call) bool {
	return preview != nil && preview.CallID == call.ID && call.Function.Name == canvasruntime.DirectorTool
}
