package runops

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type SplitReceipt struct {
	Status        string   `json:"status"`
	TaskSubmitted bool     `json:"taskSubmitted"`
	TaskID        string   `json:"taskId"`
	NodeID        string   `json:"nodeId"`
	Action        string   `json:"action"`
	Partial       bool     `json:"partial"`
	RowIDs        []string `json:"rowIds"`
	Pending       int      `json:"pendingGenerations"`
	BatchID       string   `json:"generationBatchId"`
	BatchTasks    int      `json:"batchTaskCount"`
	Fallback      bool     `json:"modelFallback"`
	Next          string   `json:"next"`
}

func StoryboardSplitReceipt(quote SplitQuote, taskID, action, nodeID string, pending int, fallback bool, batch SplitBatch) SplitReceipt {
	next := "拆镜在后台执行；写回后会通过系统通知告知结果。需要结果后再继续时，先完成本轮提交并用 finish_run.continuation 声明续接条件，不要轮询 task_get"
	if fallback {
		next = "未传模型选择，服务端使用本轮运行的文本模型拆镜。" + next
	}
	return SplitReceipt{"submitted", true, taskID, nodeID, action, quote.Partial, quote.RowIDs, pending, batch.ID, batch.ExpectedTasks, fallback, next}
}
func splitSubmitted(checkpoint json.RawMessage, view SplitView, call canvasruntime.Call, req SplitRequest, quote SplitQuote, taskID string, batch SplitBatch, action string, fallback bool, now time.Time) (SplitEffects, error) {
	pending, err := json.Marshal(struct {
		TaskID      string    `json:"taskId"`
		BatchID     string    `json:"batchId,omitempty"`
		NodeID      string    `json:"nodeId"`
		CallID      string    `json:"callId"`
		Mode        string    `json:"mode,omitempty"`
		Title       string    `json:"title,omitempty"`
		SubmittedAt time.Time `json:"submittedAt"`
	}{taskID, batch.ID, req.NodeID, call.ID, "storyboard", "分镜拆镜", now})
	if err != nil {
		return SplitEffects{}, err
	}
	values := map[string]any{"taskIds": append(view.TaskIDs, taskID), "generations": view.Generations + 1, "pendingGenerations": append(view.Pending, pending), "mediaTaskId": taskID}
	encoded := make(map[string]json.RawMessage, len(values))
	for key, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return SplitEffects{}, err
		}
		encoded[key] = raw
	}
	changes, err := splitChanges(checkpoint, encoded)
	if err != nil {
		return SplitEffects{}, err
	}
	event, err := json.Marshal(map[string]any{"toolName": "storyboard", "taskId": taskID, "nodeId": req.NodeID, "mode": "storyboard", "canvasId": view.Request.CanvasID})
	if err != nil {
		return SplitEffects{}, err
	}
	receipt, err := json.Marshal(StoryboardSplitReceipt(quote, taskID, action, req.NodeID, len(view.Pending)+1, fallback, batch))
	return SplitEffects{Changes: changes, EventKind: "generation_task_created", Event: event, Receipt: receipt}, err
}
