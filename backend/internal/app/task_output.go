package app

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// TaskSummary / TaskClientContext / TaskBillingSummary 由 task 模块定义，
// app 只做别名与适配，响应 JSON 保持逐字段一致。
type TaskSummary = taskmod.Summary

type TaskClientContext = taskmod.ClientContext

type TaskBillingSummary = taskmod.BillingSummary

func taskBillingSummary(order model.BillingOrder) *TaskBillingSummary {
	return taskmod.BillingSummaryOf(order)
}

func taskSummariesForOutput(tasks []model.Task) []TaskSummary {
	return taskmod.Summaries(tasks)
}

func taskSummariesForOutputWithBilling(tasks []model.Task, orders map[string]model.BillingOrder) []TaskSummary {
	return taskmod.SummariesWithBilling(tasks, orders)
}

func taskSummaryForOutput(task model.Task) TaskSummary {
	return taskmod.SummaryOf(task)
}

func taskClientContext(raw string) *TaskClientContext {
	return taskmod.ClientContextOf(raw)
}

func taskMediaPreview(raw string, taskType string) (string, string) {
	return taskmod.MediaPreview(raw, taskType)
}

func taskMediaPreviewWithPoster(raw string, taskType string) (string, string, string) {
	return taskmod.MediaPreviewWithPoster(raw, taskType)
}

func truncateRunes(value string, limit int) string {
	return kernel.TruncateRunes(value, limit)
}

// taskForOutput 是 task.PublicTask 的 app 侧薄壳，输出整形已整体下沉到域包。
func taskForOutput(task model.Task) *model.Task {
	value := taskmod.PublicTask(task)
	return &value
}

// publicTaskInputJSON 是 task.PublicTaskInputJSON 的 app 侧薄壳。
func publicTaskInputJSON(raw string) string {
	return taskmod.PublicTaskInputJSON(raw)
}
