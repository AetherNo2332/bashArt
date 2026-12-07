package app

import (
	"encoding/json"
	"strings"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
)

// 本文件只把持久化行映射为合同事实。执行、资源、费用与动作的投影规则在
// internal/creationplatform 内，适配层不重复解释状态。

func platformSubmissionFacts(record model.PlatformSubmission) cp.SubmissionFacts {
	var business cp.BusinessRef
	_ = json.Unmarshal([]byte(record.BusinessJSON), &business)
	return cp.SubmissionFacts{
		TaskID: record.TaskID, Fingerprint: record.Fingerprint, Capability: cp.Capability(record.Capability),
		Business: business, MaxChargeSet: record.MaxChargeSet, MaxChargeMicrocredits: record.MaxChargeMicrocredits,
	}
}

func platformTaskFacts(task model.Task) cp.TaskFacts {
	return cp.TaskFacts{
		TaskID: task.ID, State: platformTaskState(task.Status), Stage: task.Stage, Progress: task.Progress,
		MediaRecoveryPending: task.MediaRecoveryJSON != "", MediaStageCompleted: task.MediaStage == "completed",
		UpstreamSubmitted: taskUpstreamSubmitted(&task), ProviderCancelRequested: task.ProviderCancelStatus == model.ProviderCancelStatusRequested,
		ContentModerationFailure: isContentModerationFailure(task.Error), ErrorMessage: sanitizeUserVisibleError(task.Error),
		Result: platformResult(task), BillingOrderID: task.BillingOrderID,
		CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
}

func platformTaskState(status model.TaskStatus) cp.TaskState {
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

func platformBillingFacts(order model.BillingOrder) cp.BillingFacts {
	return cp.BillingFacts{
		State: platformBillingOrderState(order.Status), AmountMicrocredits: order.AmountMicrocredits,
		ActualMicrocredits: order.ActualAmountMicrocredits, RefundedMicrocredits: order.RefundedAmountMicrocredits,
	}
}

// platformBillingOrderState 把订单状态收敛为合同状态：空值表示没有订单，未知状态按待核对处理。
func platformBillingOrderState(status model.BillingStatus) cp.BillingOrderState {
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

func platformEventFacts(row model.PlatformTaskEvent) cp.EventFacts {
	position := int64(0)
	if row.Position != nil {
		position = *row.Position
	}
	return cp.EventFacts{
		Position: position, TaskID: row.TaskID, Type: cp.EventType(row.Type),
		State: platformTaskState(model.TaskStatus(row.TaskStatus)),
		MediaRecoveryPending: row.MediaPending, MediaStageCompleted: row.MediaStage == "completed",
		HasResources: row.HasResources, Billing: platformBillingOrderState(model.BillingStatus(row.BillingStatus)),
		OccurredAt: time.UnixMilli(row.OccurredAtMs).UTC(),
	}
}

// platformResult 只从 result_json 提取文本与稳定资源事实，不透出 URL、上游请求或受保护配置。
func platformResult(task model.Task) *cp.GenerationResult {
	if strings.TrimSpace(task.ResultJSON) == "" {
		return nil
	}
	var raw any
	if json.Unmarshal([]byte(task.ResultJSON), &raw) != nil {
		return nil
	}
	result := &cp.GenerationResult{Text: taskResultText(task.ResultJSON)}
	seen := map[string]bool{}
	var walk func(any)
	walk = func(value any) {
		switch item := value.(type) {
		case map[string]any:
			if id := strings.TrimSpace(stringValue(item["resourceId"])); id != "" && !seen[id] {
				seen[id] = true
				mime := stringValue(item["mimeType"])
				result.Resources = append(result.Resources, cp.ResourceRef{
					ResourceID: id, Kind: normalizeResourceKind("", mime), MimeType: mime,
					Bytes: int64(intValue(item["bytes"])), Width: intValue(item["width"]), Height: intValue(item["height"]), DurationMs: int64(intValue(item["durationMs"])),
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
