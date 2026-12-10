package mediaflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/kernel"
)

func cloudAgentMediaBatchSummary(batch *cloudAgentMediaBatch, includeAll bool) map[string]any {
	counts := batch.counts()
	items := []map[string]any{}
	for index, item := range batch.Items {
		if !includeAll && item.Status == cloudAgentMediaBatchItemPending && len(batch.Items) > 12 {
			continue
		}
		entry := map[string]any{"index": index, "nodeId": item.NodeID, "title": kernel.TruncateRunes(item.Title, 60), "status": item.Status}
		if taskID := item.taskID(); taskID != "" {
			entry["taskId"] = taskID
		}
		if item.Error != "" {
			entry["error"] = kernel.TruncateRunes(item.Error, 90)
		}
		if item.Attempts > 0 {
			entry["attempts"] = item.Attempts
		}
		items = append(items, entry)
	}
	return map[string]any{
		"batchId": batch.ID, "mode": batch.Mode, "phase": batch.Phase, "concurrency": batch.Concurrency,
		"total": counts["total"], "pending": counts[cloudAgentMediaBatchItemPending], "submitted": counts[cloudAgentMediaBatchItemSubmitted],
		"succeeded": counts[cloudAgentMediaBatchItemSucceeded], "failed": counts[cloudAgentMediaBatchItemFailed], "cancelled": counts[cloudAgentMediaBatchItemCancelled],
		"items": items,
	}
}

func (s *Runtime) emitCloudAgentMediaBatchProgress(runID string, state *mediaState, changed ...int) {
	batch := state.MediaBatch
	if batch == nil {
		return
	}
	summary := cloudAgentMediaBatchSummary(batch, true)
	if len(changed) > 0 {
		items := []map[string]any{}
		all, _ := summary["items"].([]map[string]any)
		for _, index := range changed {
			if index >= 0 && index < len(all) {
				items = append(items, all[index])
			}
		}
		summary["items"] = items
		summary["delta"] = true
	}
	counts := batch.counts()
	summary["text"] = fmt.Sprintf("批量生成：完成 %d / %d，运行 %d，失败 %d", counts[cloudAgentMediaBatchItemSucceeded], counts["total"], counts[cloudAgentMediaBatchItemSubmitted], counts[cloudAgentMediaBatchItemFailed])
	summary["callId"] = batch.CallID
	state.event(runID, "media_batch_progress", summary)
}

func cloudAgentMediaBatchResult(batch *cloudAgentMediaBatch) map[string]any {
	result := cloudAgentMediaBatchSummary(batch, false)
	failed := []string{}
	for index, item := range batch.Items {
		if item.Status == cloudAgentMediaBatchItemFailed {
			label := fmt.Sprintf("#%d《%s》", index+1, kernel.TruncateRunes(item.Title, 30))
			if item.Error != "" {
				label += "：" + kernel.TruncateRunes(item.Error, 40)
			}
			failed = append(failed, label)
		}
	}
	counts := batch.counts()
	switch batch.Phase {
	case cloudAgentMediaBatchPhaseCanaryDone:
		canary := batch.Items[0]
		result["summary"] = fmt.Sprintf("试跑完成：第 1 条%s，其余 %d 条等待放行", map[string]string{cloudAgentMediaBatchItemSucceeded: "成功", cloudAgentMediaBatchItemFailed: "失败"}[canary.Status], counts[cloudAgentMediaBatchItemPending])
		result["next"] = "成功时先用 canvas_inspect_image 查看试跑结果，再调用 media_batch_control（action=continue）放行其余条目；失败时按原因调整后用 action=retry 重试第 1 条，或 action=cancel 结束本批"
	default:
		summary := fmt.Sprintf("批次完成：成功 %d / %d", counts[cloudAgentMediaBatchItemSucceeded], counts["total"])
		if len(failed) > 0 {
			summary += "，失败 " + strings.Join(failed, "；")
		}
		if counts[cloudAgentMediaBatchItemCancelled] > 0 {
			summary += fmt.Sprintf("，取消 %d", counts[cloudAgentMediaBatchItemCancelled])
		}
		result["summary"] = kernel.TruncateRunes(summary, 600)
		result["next"] = "结果已逐条回写画布节点。可用 canvas_inspect_image 抽查画面；失败或不满意的条目可在重试额度内调用 media_batch_control（action=retry）重跑，不会再次审批"
	}
	return result
}

func cloudAgentMediaBatchRetryable(batch *cloudAgentMediaBatch) bool {
	for _, item := range batch.Items {
		if item.Attempts < batch.MaxRetries && (item.Status == cloudAgentMediaBatchItemFailed || item.Status == cloudAgentMediaBatchItemSucceeded) {
			return true
		}
	}
	return false
}

func BatchSummary(raw json.RawMessage, includeAll bool) (json.RawMessage, error) {
	var batch cloudAgentMediaBatch
	if err := json.Unmarshal(raw, &batch); err != nil {
		return nil, err
	}
	return json.Marshal(cloudAgentMediaBatchSummary(&batch, includeAll))
}
