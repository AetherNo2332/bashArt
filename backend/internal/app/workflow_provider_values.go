// 工作流字段取值规则（字段解析、取值换算、严格校验）已迁到
// internal/tools/workflow；app 只保留仍在管理端与本包提交路径使用的窄转发，
// 避免同一规则出现第二份实现。

package app

import (
	workflowtools "yingce/backend/internal/tools/workflow"
)

// workflowFieldsFromManagement 解码管理端字段映射；字段采集本身仍属本包，
// 因为它依赖 RunningHub 工作流 JSON 的节点遍历。
func workflowFieldsFromManagement(workflow map[string]interface{}, mode string) ([]WorkflowField, error) {
	return workflowtools.DecodeWorkflowFields(collectManagementWorkflowFields(workflow, mode))
}

func runningHubPromptFallback(workflow map[string]interface{}, prompt string) []map[string]any {
	return workflowtools.RunningHubPromptFallback(workflow, prompt)
}

func isWorkflowLinkValue(value interface{}) bool {
	return workflowtools.IsWorkflowLinkValue(value)
}

func isWorkflowPromptFieldName(value string) bool {
	return workflowtools.IsWorkflowPromptFieldName(value)
}

func workflowNodeMetaTitle(node map[string]interface{}) string {
	return workflowtools.WorkflowNodeMetaTitle(node)
}
