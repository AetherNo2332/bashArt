package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/plan"
)

type CanvasWriteResult struct {
	Result    json.RawMessage
	ToolError error
	Cursor    *plan.PlanState
	Events    []FacadeEvent
}

type DirectorWriteResult struct {
	Result json.RawMessage
	Plan   *canvasruntime.DirectorPlanSnapshot
}

// WriteDispatch is already bound to the transaction, actor, target, policy and
// delivered read ledger. Ops must require a read; Bind receives ContextBound.
// This port cannot open a repository or invent an owner from call arguments.
type WriteDispatch interface {
	BuildBoard(canvasruntime.Call) (json.RawMessage, error)
	Ops(canvasruntime.Call) (json.RawMessage, error)
	Bind(canvasruntime.Call, bool) (json.RawMessage, error)
	History(canvasruntime.Call) (json.RawMessage, error)
	Director(canvasruntime.Call) (DirectorWriteResult, error)
	Arrange(canvasruntime.Call) (json.RawMessage, error)
	Table(canvasruntime.Call) (json.RawMessage, error)
	Character(canvasruntime.Call) (json.RawMessage, error)
	ShortplayAsset(canvasruntime.Call) (json.RawMessage, error)
	Facade(canvasruntime.Call) (json.RawMessage, *plan.PlanState, error)
}

type CanvasWriteScope struct {
	RunID, CanvasID string
	ContextBound    bool
}

func DispatchCanvasWrite(port WriteDispatch, scope CanvasWriteScope, call canvasruntime.Call) (CanvasWriteResult, bool) {
	kind := canvasruntime.ClassifyWriteTool(call.Function.Name, canvasruntime.WriteCall(call))
	if kind == canvasruntime.NotWriteTool {
		return CanvasWriteResult{}, false
	}
	if missing(port) {
		return CanvasWriteResult{ToolError: ErrUnavailable}, true
	}
	var out CanvasWriteResult
	switch kind {
	case canvasruntime.WriteBuildBoard:
		out.Result, out.ToolError = port.BuildBoard(call)
	case canvasruntime.WriteOps:
		out.Result, out.ToolError = port.Ops(call)
	case canvasruntime.WriteBind:
		out.Result, out.ToolError = port.Bind(call, scope.ContextBound)
	case canvasruntime.WriteHistory:
		out.Result, out.ToolError = port.History(call)
	case canvasruntime.WriteDirector:
		var result DirectorWriteResult
		result, out.ToolError = port.Director(call)
		out.Result = result.Result
		if out.ToolError == nil {
			if result.Plan == nil {
				out.ToolError = ErrUnavailable
				break
			}
			p := result.Plan
			out.Events = []FacadeEvent{{RunID: scope.RunID, Kind: "director_open", Payload: canvasruntime.DirectorOpenPayload(scope.CanvasID, p.NodeID, p.SceneID, p.ShotID, p.Args.Action, "")}}
		}
	case canvasruntime.WriteArrange:
		out.Result, out.ToolError = port.Arrange(call)
	case canvasruntime.WriteTable:
		out.Result, out.ToolError = port.Table(call)
	case canvasruntime.WriteCharacter:
		out.Result, out.ToolError = port.Character(call)
	case canvasruntime.WriteShortplayAsset:
		out.Result, out.ToolError = port.ShortplayAsset(call)
	case canvasruntime.WriteFacade:
		out.Result, out.Cursor, out.ToolError = port.Facade(call)
	}
	return out, true
}
