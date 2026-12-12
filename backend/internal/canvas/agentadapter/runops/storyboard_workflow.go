package runops

import (
	"encoding/json"
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type WorkflowFacts struct {
	CanvasID, LastStepTaskID string
	Step                     int
}

func ResolveWorkflowIDs(userID, runID string, facts WorkflowFacts, call canvasruntime.Call) (canvasruntime.Call, error) {
	if call.Function.Name != "canvas_create_storyboard" && call.Function.Name != "canvas_create_character" && call.Function.Name != "canvas_edit_storyboard" {
		return call, nil
	}
	var fields map[string]json.RawMessage
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &fields); err != nil {
		return call, agentruntime.JSONArgumentError(err)
	}
	if call.Function.Name == "canvas_edit_storyboard" {
		var action string
		if err := json.Unmarshal(fields["action"], &action); err != nil {
			return call, agentruntime.JSONArgumentError(err)
		}
		if action == "append" || action == "append_rows" {
			// These inputs are checkpointed while approval is pending. Rebuild the
			// seed on restart without rewriting the original, schema-validated call.
			call.MutationID = agentruntime.ExecutionID(userID, fmt.Sprintf("storyboard-append:%s:%s:%d:%s:%s", facts.CanvasID, runID, facts.Step, facts.LastStepTaskID, call.ID))
		}
		return call, nil
	}
	var id string
	if raw, exists := fields["nodeId"]; exists {
		if err := json.Unmarshal(raw, &id); err != nil {
			return call, agentruntime.JSONArgumentError(err)
		}
	}
	if id != "" {
		return call, nil
	}
	id = agentruntime.ExecutionID(userID, fmt.Sprintf("%s:%s:%s:%d:%s:%s", call.Function.Name, facts.CanvasID, runID, facts.Step, facts.LastStepTaskID, call.ID))
	fields["nodeId"], _ = json.Marshal(id)
	raw, err := json.Marshal(fields)
	if err != nil {
		return call, err
	}
	call.Function.Arguments = string(raw)
	return call, nil
}
