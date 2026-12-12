package mediaflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

type cloudAgentPendingGeneration struct {
	TaskID      string    `json:"taskId"`
	BatchID     string    `json:"batchId,omitempty"`
	NodeID      string    `json:"nodeId"`
	CallID      string    `json:"callId"`
	Mode        string    `json:"mode,omitempty"`
	Title       string    `json:"title,omitempty"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// GenerationOutcome is the durable settled-generation notice entry.
type GenerationOutcome struct {
	TaskID      string `json:"taskId"`
	NodeID      string `json:"nodeId"`
	Mode        string `json:"mode,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status"`
	Summary     string `json:"summary"`
	Error       string `json:"error,omitempty"`
	SplitResult any    `json:"splitResult,omitempty"`
	// VersionID/Adopted 只在原位生成新版本时出现：新版本 ID 与是否已自动采用。
	VersionID string `json:"versionId,omitempty"`
	Adopted   *bool  `json:"adopted,omitempty"`
}

type cloudAgentGenerationOutcome = GenerationOutcome

type pendingGeneration = cloudAgentPendingGeneration

// PendingGeneration exposes the existing typed checkpoint entry without copying state.
type PendingGeneration = cloudAgentPendingGeneration

func cloudAgentGenerationTerminal(status model.TaskStatus) bool {
	return status != model.TaskStatusQueued && status != model.TaskStatusRunning
}

func cloudAgentGenerationSubmittedReceipt(item cloudAgentPendingGeneration, pending int, batchTasks int) map[string]any {
	return map[string]any{
		"status": "submitted", "taskSubmitted": true, "taskId": item.TaskID, "nodeId": item.NodeID, "mode": item.Mode,
		"pendingGenerations": pending, "generationBatchId": item.BatchID, "batchTaskCount": batchTasks,
		"next": "生成在后台进行，完成后会以系统通知告诉你结果；期间可以继续其他工作。需要生成结果后再继续时，先完成本轮提交并用 finish_run.continuation 声明续接条件",
	}
}

func cloudAgentGenerationNoticeText(outcomes []cloudAgentGenerationOutcome, remaining int) string {
	var b strings.Builder
	b.WriteString("[系统通知] 生成结果：")
	for index, outcome := range outcomes {
		if index > 0 {
			b.WriteString("；")
		}
		label := outcome.Title
		if label == "" {
			label = outcome.Mode
		}
		fmt.Fprintf(&b, "%s（nodeId %s）%s", label, outcome.NodeID, outcome.Summary)
		if outcome.SplitResult != nil {
			raw, _ := json.Marshal(outcome.SplitResult)
			b.WriteString("；行对应关系：" + string(raw))
		}
		if outcome.Error != "" {
			b.WriteString("：" + outcome.Error)
		}
	}
	if remaining > 0 {
		fmt.Fprintf(&b, "。还有 %d 个生成在进行。", remaining)
	} else {
		b.WriteString("。")
	}
	return b.String()
}

func LegacyBlocking(taskID string, pending int, current Call, hasResult bool) bool {
	return taskID != "" && pending == 0 && current.Function.Name == "generate_media" && !hasResult
}

func SubmittedReceipt(raw json.RawMessage, pending, batchTasks int) (json.RawMessage, error) {
	var item pendingGeneration
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	return SubmittedReceiptFrom(item, pending, batchTasks)
}

// SubmittedReceiptFrom builds the submitted receipt directly from the typed
// checkpoint entry without a JSON round trip.
func SubmittedReceiptFrom(item PendingGeneration, pending, batchTasks int) (json.RawMessage, error) {
	return json.Marshal(cloudAgentGenerationSubmittedReceipt(item, pending, batchTasks))
}

func GenerationNotice(raw json.RawMessage, remaining int) (string, error) {
	var outcomes []GenerationOutcome
	if err := json.Unmarshal(raw, &outcomes); err != nil {
		return "", err
	}
	return GenerationNoticeFrom(outcomes, remaining), nil
}

// GenerationNoticeFrom renders the notice directly from typed outcomes.
func GenerationNoticeFrom(outcomes []GenerationOutcome, remaining int) string {
	return cloudAgentGenerationNoticeText(outcomes, remaining)
}

// MergeGenerationOutcomes keeps the newest maxEvents entries of a previous
// notice and the current outcomes.
func MergeGenerationOutcomes(previous, outcomes []GenerationOutcome, maxEvents int) []GenerationOutcome {
	merged := make([]GenerationOutcome, 0, len(previous)+len(outcomes))
	merged = append(merged, previous...)
	merged = append(merged, outcomes...)
	if maxEvents > 0 && len(merged) > maxEvents {
		merged = merged[len(merged)-maxEvents:]
	}
	return merged
}
