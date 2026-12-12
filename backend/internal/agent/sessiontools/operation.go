package sessiontools

import (
	"yingce/backend/internal/agent/pi"
	agentscheduler "yingce/backend/internal/agent/scheduler"
)

// OperationCall is the minimal call identity the operations view needs.
type OperationCall struct{ ID, Name string }

// OperationReceiptFromPi converts the Pi tool receipt into the scheduler
// operation receipt. Both structs are wire contracts; the conversion stays
// explicit so neither owner becomes a second receipt shape.
func OperationReceiptFromPi(v *pi.ToolReceipt) *agentscheduler.ToolReceipt {
	if v == nil {
		return nil
	}
	return &agentscheduler.ToolReceipt{Suspended: v.Suspended, OperationID: v.OperationID, CallID: v.CallID, Pending: v.Pending, Result: v.Result, IsError: v.IsError, Terminated: v.Terminated}
}

func OperationReceiptToPi(v *agentscheduler.ToolReceipt) *pi.ToolReceipt {
	if v == nil {
		return nil
	}
	return &pi.ToolReceipt{Suspended: v.Suspended, OperationID: v.OperationID, CallID: v.CallID, Pending: v.Pending, Result: v.Result, IsError: v.IsError, Terminated: v.Terminated}
}

// OperationView projects the loaded batch cursor and receipt into the
// scheduler's operation view without moving runtime state into the owner.
func OperationView(batchTaskID string, callIndex int, calls []OperationCall, receipt *pi.ToolReceipt) agentscheduler.OperationView {
	view := agentscheduler.OperationView{BatchTaskID: batchTaskID, CallIndex: callIndex, Receipt: OperationReceiptFromPi(receipt)}
	view.Calls = make([]agentscheduler.OperationCall, 0, len(calls))
	for _, call := range calls {
		view.Calls = append(view.Calls, agentscheduler.OperationCall{ID: call.ID, Name: call.Name})
	}
	return view
}
