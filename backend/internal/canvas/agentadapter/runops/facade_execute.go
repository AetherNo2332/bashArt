package runops

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/execute"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/canvascommand/plan"
)

// CommandView owns only the execution cursor and the decision for this call.
// The caller binds all facade effects to its staged transaction before calling.
type CommandView struct {
	Cursor                             *plan.PlanState
	ApprovalDecision, ApprovalCallHash string
}

func ExecuteCommand(ctx context.Context, f facade.Facade, runtime canvascommand.Context, call canvasruntime.Call, view CommandView) (execute.Receipt, *plan.PlanState, error) {
	if missing(f) {
		return execute.Receipt{}, nil, ErrUnavailable
	}
	compiled, err := f.Compile(ctx, ToFacadeCall(call))
	if err != nil {
		return execute.Receipt{}, nil, err
	}
	cursor := view.Cursor
	if cursor == nil || cursor.PlanID != call.ID {
		cursor = &plan.PlanState{PlanID: call.ID}
	} else {
		raw, err := json.Marshal(cursor)
		if err != nil {
			return execute.Receipt{}, nil, err
		}
		var copied plan.PlanState
		if err = json.Unmarshal(raw, &copied); err != nil {
			return execute.Receipt{}, nil, err
		}
		cursor = &copied
	}
	approved := view.ApprovalDecision == "approve" && view.ApprovalCallHash == canvasruntime.ApprovalCallHash(call)
	for _, op := range compiled.Ops {
		if cursor.DecisionFor(op.ID) != "" {
			continue
		}
		auto := runtime.PermissionMode == "auto" && (op.Effect == canvascommand.EffectGenerate || op.Effect == canvascommand.EffectDataWrite)
		if approved || auto {
			cursor.Decide(op.ID, "approve")
		}
	}
	receipt, next, err := f.Execute(ctx, runtime, ToFacadeCall(call), cursor)
	if err != nil {
		return receipt, nil, err
	}
	return receipt, next, nil
}
func PreexecuteCommand(ctx context.Context, f facade.Facade, runtime canvascommand.Context, call canvasruntime.Call, program *Program) (execute.Receipt, error) {
	if program == nil || len(program.Ops) == 0 {
		return execute.Receipt{}, canvasruntime.CanvasShellError("invalid_value", "命令没有编译出任何操作；这是服务端缺陷，请报告")
	}
	if missing(f) {
		return execute.Receipt{}, ErrUnavailable
	}
	class, err := f.Classify(ctx, ToFacadeCall(call))
	if err != nil {
		return execute.Receipt{}, err
	}
	if class != canvascommand.ClassRead {
		return execute.Receipt{}, canvasruntime.CanvasShellError("invalid_value", "写命令不能走预执行通道；预执行必须零副作用")
	}
	receipt, _, err := f.Execute(ctx, runtime, ToFacadeCall(call), nil)
	return receipt, err
}
