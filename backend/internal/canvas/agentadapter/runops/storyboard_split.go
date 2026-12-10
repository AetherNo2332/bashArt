package runops

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/kernel"
)

// SplitView contains read facts only. Writes compare and patch the original raw
// fields, preserving unknown pending-generation/approval data and canonical.
type SplitView struct {
	TaskIDs     []string             `json:"taskIds"`
	Pending     []json.RawMessage    `json:"pendingGenerations"`
	Generations int                  `json:"generations"`
	Calls       []canvasruntime.Call `json:"calls"`
	CallIndex   int                  `json:"callIndex"`
	Step        int                  `json:"step"`
	Approval    *struct {
		ID        string `json:"approvalId"`
		QuoteHash string `json:"quoteHash"`
	} `json:"approval"`
	Request struct {
		CanvasID, PermissionMode, ChannelID, ChannelModelKey string
		Budget                                               struct {
			MaxCredits         float64
			MaxGenerationTasks int
		}
	} `json:"request"`
}
type SplitRequest struct {
	NodeID, Request, LogicalModelID, ClientID, OperationID string
	RowIDs                                                 []string
	ShotCount, ShotDurationSeconds                         int
	Config                                                 json.RawMessage
}
type SplitAdmission struct {
	ID, RunID, ApprovalID string
	MaxCharge             int64
}
type SplitQuote struct {
	Key, Hash string
	Amount    int64
	Partial   bool
	RowIDs    []string
}
type SplitBatch struct {
	ID            string
	ExpectedTasks int
}
type SplitEffects struct {
	Changes         []checkpointpatch.Change
	EventKind       string
	Event           json.RawMessage
	Receipt         json.RawMessage
	WaitingApproval bool
}
type SplitTransaction interface {
	SubmitSplit() (string, error)
	RegisterSplitBatch(taskID, nodeID string) (SplitBatch, error)
	CommitSplit(SplitEffects) error
}
type SplitOperation interface {
	SplitModelReader
	SplitOrders(taskIDs []string) ([]int64, error)
	PrepareSplit(SplitRequest, SplitAdmission) (SplitQuote, error)
	VerifySplitQuote(hash, key string) error
	WithSplitTransaction(func(SplitTransaction) error) error
	RecordSplit(canvasruntime.Call, error) error
	WakeSplit()
}

func SplitGate(pending, maxPending, generations, maxTasks int, action string, rows []string) error {
	if (action == "resplit" && len(rows) == 0) || (action == "split" && len(rows) > 0) {
		return canvasruntime.CloudAgentFieldError("rowIds", "invalid_value", "resplit 必须指定连续镜头；split 不接受 rowIds")
	}
	if pending >= maxPending || (maxTasks > 0 && generations >= maxTasks) {
		return kernel.BadAuthRequest("本轮生成数量已达到上限，请等待已有任务完成或调整预算")
	}
	return nil
}
func ExecuteStoryboardSplit(op SplitOperation, checkpoint json.RawMessage, userID, runID string, call canvasruntime.Call, fields json.RawMessage, action string, maxPending int) error {
	if missing(op) {
		return ErrUnavailable
	}
	var view SplitView
	if err := json.Unmarshal(checkpoint, &view); err != nil {
		return err
	}
	var args map[string]any
	if err := json.Unmarshal(fields, &args); err != nil {
		return err
	}
	rows := splitRows(args["rowIds"])
	if err := SplitGate(len(view.Pending), maxPending, view.Generations, view.Request.Budget.MaxGenerationTasks, action, rows); err != nil {
		return op.RecordSplit(call, err)
	}
	orders, err := op.SplitOrders(view.TaskIDs)
	if err != nil {
		return err
	}
	remaining := int64(math.Floor(view.Request.Budget.MaxCredits * float64(billing.CreditScale)))
	for _, amount := range orders {
		remaining -= amount
	}
	if remaining < 0 {
		return op.RecordSplit(call, kernel.BadAuthRequest("Agent 累计预算已耗尽"))
	}
	selection, err := ResolveSplitSelection(op, fields, view.Request.ChannelID, view.Request.ChannelModelKey)
	if err != nil {
		return op.RecordSplit(call, err)
	}
	if selection.LogicalModelID != "" && (selection.ChannelID != "" || selection.ModelKey != "") {
		return op.RecordSplit(call, canvasruntime.CloudAgentFieldError("logicalModelId", "mutually_exclusive", "模型选择不能并用"))
	}
	config, err := json.Marshal(map[string]string{"channelId": selection.ChannelID, "channelModelKey": selection.ModelKey, "model": selection.ModelKey})
	if err != nil {
		return err
	}
	req := SplitRequest{NodeID: stringValue(args["nodeId"]), RowIDs: rows, Request: stringValue(args["request"]), ShotCount: int(previs.NumberValue(args["shotCount"], 0)), ShotDurationSeconds: int(previs.NumberValue(args["shotDurationSeconds"], 0)), LogicalModelID: selection.LogicalModelID, Config: config, ClientID: "cloud-agent", OperationID: agentruntime.ExecutionID(userID, fmt.Sprintf("storyboard:%s:%d:%s", runID, view.Step, call.ID))}
	admission := SplitAdmission{ID: agentruntime.ExecutionID(userID, fmt.Sprintf("%s:task:%d", runID, len(view.TaskIDs))), RunID: runID, MaxCharge: remaining}
	if view.Approval != nil {
		admission.ApprovalID = view.Approval.ID
	}
	quote, err := op.PrepareSplit(req, admission)
	if err != nil {
		return op.RecordSplit(call, err)
	}
	if view.Approval != nil {
		if err = op.VerifySplitQuote(view.Approval.QuoteHash, quote.Key); err != nil {
			return op.RecordSplit(call, err)
		}
	}
	err = op.WithSplitTransaction(func(tx SplitTransaction) error {
		return commitStoryboardSplit(tx, checkpoint, view, runID, call, req, quote, action, selection.Fallback)
	})
	if err != nil {
		return op.RecordSplit(call, err)
	}
	op.WakeSplit()
	return nil
}
func splitRows(value any) []string {
	var rows []string
	if values, ok := value.([]any); ok {
		for _, value := range values {
			if text := stringValue(value); text != "" {
				rows = append(rows, text)
			}
		}
	}
	return rows
}
func commitStoryboardSplit(tx SplitTransaction, checkpoint json.RawMessage, view SplitView, runID string, call canvasruntime.Call, req SplitRequest, quote SplitQuote, action string, fallback bool) error {
	if missing(tx) {
		return ErrUnavailable
	}
	if view.Request.PermissionMode == "request_approval" && view.Approval == nil {
		effects, err := splitApproval(checkpoint, view, runID, quote, action)
		if err != nil {
			return err
		}
		return tx.CommitSplit(effects)
	}
	taskID, err := tx.SubmitSplit()
	if err != nil {
		return err
	}
	batch, err := tx.RegisterSplitBatch(taskID, req.NodeID)
	if err != nil {
		return err
	}
	effects, err := splitSubmitted(checkpoint, view, call, req, quote, taskID, batch, action, fallback, time.Now().UTC())
	if err != nil {
		return err
	}
	return tx.CommitSplit(effects)
}
func splitApproval(checkpoint json.RawMessage, view SplitView, runID string, quote SplitQuote, action string) (SplitEffects, error) {
	if view.CallIndex < 0 || view.CallIndex >= len(view.Calls) {
		return SplitEffects{}, ErrUnavailable
	}
	call := view.Calls[view.CallIndex]
	preview := agentadapter.MutationPreview{Kind: "canvas_mutation", Title: "确认分镜拆镜", Description: fmt.Sprintf("从画布剧情和风格执行%s，预计费用 %.4f 积分；结果由服务端写回。", action, float64(quote.Amount)/float64(billing.CreditScale))}
	approval := struct {
		ID        string                       `json:"approvalId"`
		Call      canvasruntime.Call           `json:"call"`
		CallHash  string                       `json:"callHash"`
		Preview   agentadapter.MutationPreview `json:"preview"`
		QuoteHash string                       `json:"quoteHash"`
	}{fmt.Sprintf("%s-%d-%d", runID, view.Step, view.CallIndex), call, canvasruntime.ApprovalCallHash(call), preview, quote.Hash}
	raw, err := json.Marshal(approval)
	if err != nil {
		return SplitEffects{}, err
	}
	changes, err := splitChanges(checkpoint, map[string]json.RawMessage{"approval": raw})
	if err != nil {
		return SplitEffects{}, err
	}
	event, err := json.Marshal(map[string]any{"approvalId": approval.ID, "toolName": "storyboard", "arguments": json.RawMessage(call.Function.Arguments), "preview": preview, "text": preview.Description})
	return SplitEffects{Changes: changes, WaitingApproval: true, EventKind: "approval_requested", Event: event}, err
}
func splitChanges(checkpoint json.RawMessage, values map[string]json.RawMessage) ([]checkpointpatch.Change, error) {
	var before map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &before); err != nil {
		return nil, err
	}
	if before == nil {
		return nil, ErrUnavailable
	}
	changes := make([]checkpointpatch.Change, 0, len(values))
	for _, key := range []string{"approval", "taskIds", "generations", "pendingGenerations", "mediaTaskId"} {
		if value, ok := values[key]; ok {
			changes = append(changes, checkpointpatch.Change{Path: []string{key}, Before: before[key], After: value})
		}
	}
	return changes, nil
}
