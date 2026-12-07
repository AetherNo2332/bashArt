// Package store 把持久化行映射为创作平台合同事实。
//
// 执行、资源、费用与动作的投影规则在 internal/creationplatform 内；这里只解释
// 数据库枚举与结果 JSON，不重复实现状态机。组合根把 repository 查询结果交给
// 这些函数，再交给平台端口。
package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
)

// SubmissionFacts 把提交记录映射为幂等回放事实，业务归属按 JSON 解码。
func SubmissionFacts(record model.PlatformSubmission) cp.SubmissionFacts {
	var business cp.BusinessRef
	_ = json.Unmarshal([]byte(record.BusinessJSON), &business)
	return cp.SubmissionFacts{
		TaskID: record.TaskID, Fingerprint: record.Fingerprint, Capability: cp.Capability(record.Capability),
		Business: business, MaxChargeSet: record.MaxChargeSet, MaxChargeMicrocredits: record.MaxChargeMicrocredits,
	}
}

// TaskFacts 把任务行映射为合同事实；错误文本按既有脱敏规则处理。
func TaskFacts(task model.Task) cp.TaskFacts {
	return cp.TaskFacts{
		TaskID: task.ID, State: TaskState(task.Status), Stage: task.Stage, Progress: task.Progress,
		MediaRecoveryPending: task.MediaRecoveryJSON != "", MediaStageCompleted: task.MediaStage == "completed",
		UpstreamSubmitted: taskmod.UpstreamSubmitted(&task), ProviderCancelRequested: task.ProviderCancelStatus == model.ProviderCancelStatusRequested,
		ContentModerationFailure: provider.IsContentModerationFailure(task.Error), ErrorMessage: taskmod.SanitizeUserVisibleError(task.Error),
		Result: Result(task), BillingOrderID: task.BillingOrderID,
		CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
}

// TaskState 把持久化状态收敛为合同状态，未知状态按进行中处理。
func TaskState(status model.TaskStatus) cp.TaskState {
	switch status {
	case model.TaskStatusQueued:
		return cp.TaskStateQueued
	case model.TaskStatusRunning:
		return cp.TaskStateRunning
	case model.TaskStatusSucceeded:
		return cp.TaskStateSucceeded
	case model.TaskStatusFailed:
		return cp.TaskStateFailed
	case model.TaskStatusCancelled:
		return cp.TaskStateCancelled
	case model.TaskStatusSubmissionUncertain:
		return cp.TaskStateUncertain
	default:
		return cp.TaskStateUnknown
	}
}

// BillingFacts 把费用订单映射为只读事实；金额保持整数微积分。
func BillingFacts(order model.BillingOrder) cp.BillingFacts {
	return cp.BillingFacts{
		State: BillingOrderState(order.Status), AmountMicrocredits: order.AmountMicrocredits,
		ActualMicrocredits: order.ActualAmountMicrocredits, RefundedMicrocredits: order.RefundedAmountMicrocredits,
	}
}

// BillingOrderState 把订单状态收敛为合同状态：空值表示没有订单，未知状态按待核对处理。
func BillingOrderState(status model.BillingStatus) cp.BillingOrderState {
	switch status {
	case "":
		return cp.BillingOrderUnknown
	case model.BillingStatusReserved:
		return cp.BillingOrderReserved
	case model.BillingStatusRunning:
		return cp.BillingOrderRunning
	case model.BillingStatusSettled:
		return cp.BillingOrderSettled
	case model.BillingStatusRefunded:
		return cp.BillingOrderRefunded
	default:
		return cp.BillingOrderUncertain
	}
}

// EventFacts 把任务事件行映射为合同事件事实。
func EventFacts(row model.PlatformTaskEvent) cp.EventFacts {
	position := int64(0)
	if row.Position != nil {
		position = *row.Position
	}
	return cp.EventFacts{
		Position: position, TaskID: row.TaskID, Type: cp.EventType(row.Type),
		State:                TaskState(model.TaskStatus(row.TaskStatus)),
		MediaRecoveryPending: row.MediaPending, MediaStageCompleted: row.MediaStage == "completed",
		HasResources: row.HasResources, Billing: BillingOrderState(model.BillingStatus(row.BillingStatus)),
		OccurredAt: time.UnixMilli(row.OccurredAtMs).UTC(),
	}
}

// Result 只从 result_json 提取文本与稳定资源事实，不透出 URL、上游请求或受保护配置。
func Result(task model.Task) *cp.GenerationResult {
	if strings.TrimSpace(task.ResultJSON) == "" {
		return nil
	}
	var raw any
	if json.Unmarshal([]byte(task.ResultJSON), &raw) != nil {
		return nil
	}
	result := &cp.GenerationResult{Text: text.TaskResultText(task.ResultJSON)}
	seen := map[string]bool{}
	var walk func(any)
	walk = func(value any) {
		switch item := value.(type) {
		case map[string]any:
			if id := strings.TrimSpace(plainValue(item["resourceId"])); id != "" && !seen[id] {
				seen[id] = true
				mime := plainValue(item["mimeType"])
				result.Resources = append(result.Resources, cp.ResourceRef{
					ResourceID: id, Kind: assets.NormalizeResourceKind("", mime), MimeType: mime,
					Bytes: int64(assets.IntValue(item["bytes"])), Width: assets.IntValue(item["width"]),
					Height: assets.IntValue(item["height"]), DurationMs: int64(assets.IntValue(item["durationMs"])),
				})
			}
			for _, child := range item {
				walk(child)
			}
		case []any:
			for _, child := range item {
				walk(child)
			}
		}
	}
	walk(raw)
	if result.Text == "" && len(result.Resources) == 0 {
		return nil
	}
	return result
}

func plainValue(value any) string {
	textValue := strings.TrimSpace(fmt.Sprint(value))
	if textValue == "<nil>" {
		return ""
	}
	return textValue
}
