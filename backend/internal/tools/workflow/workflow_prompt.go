// RunningHub nodeInfoList 组装与 Prompt 节点推断。
//
// nodeInfoList 只接受字符串 fieldValue；节点拓扑里已连接或属于节点自身尺寸链的
// 输入不能被旧字段映射覆盖，因此发送前要逐字段判断。

package workflow

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
)

// RunningHubNodeInfo 把字段映射解析成 nodeInfoList；必填字段缺失或校验失败时
// 拒绝提交。
func RunningHubNodeInfo(fields []generation.WorkflowField, files map[string]string, input generation.Input, workflow map[string]interface{}) ([]map[string]any, error) {
	items := make([]map[string]any, 0, len(fields)+3)
	for _, field := range fields {
		item, err := runningHubNodeInfoItem(field, files, input, workflow)
		if err != nil {
			return nil, err
		}
		if item != nil {
			items = append(items, item)
		}
	}
	return items, nil
}

func runningHubNodeInfoItem(field generation.WorkflowField, files map[string]string, input generation.Input, workflow map[string]interface{}) (map[string]any, error) {
	if field.Enabled != nil && !*field.Enabled || strings.TrimSpace(field.NodeID) == "" || strings.TrimSpace(field.FieldName) == "" {
		return nil, nil
	}
	// RunningHub 的 nodeInfoList 只接受字符串 fieldValue。部分内部节点不会把
	// 字符串恢复为数值，因此安全边界必须由服务端强制执行，不能依赖前端隐藏。
	if isRunningHubUnsafeInternalField(workflow, field) {
		return nil, nil
	}
	value, present, err := ResolveWorkflowFieldValue(field, files, input)
	if err != nil {
		return nil, err
	}
	if !present {
		if field.Required {
			return nil, fmt.Errorf("工作流字段 %s 缺少值", workflowFieldIdentifier(field))
		}
		return nil, nil
	}
	if err := ValidateRunningHubWorkflowFieldValue(field, value); err != nil {
		return nil, err
	}
	encoded := workflowScalarString(value)
	if !shouldSendRunningHubWorkflowField(workflow, field, encoded) {
		return nil, nil
	}
	return map[string]any{"nodeId": field.NodeID, "fieldName": field.FieldName, "fieldValue": encoded}, nil
}

func shouldSendRunningHubWorkflowField(workflow map[string]interface{}, field generation.WorkflowField, encoded string) bool {
	if len(workflow) == 0 {
		// AI App 只有公开参数列表，没有可用于比较的工作流 JSON。
		return true
	}
	node, ok := workflow[strings.TrimSpace(field.NodeID)].(map[string]interface{})
	if !ok {
		return true
	}
	inputs, ok := node["inputs"].(map[string]interface{})
	if !ok {
		return true
	}
	original, exists := inputs[strings.TrimSpace(field.FieldName)]
	if exists && IsWorkflowLinkValue(original) {
		// 已连接输入属于工作流拓扑，不能被旧字段映射拆成字符串覆盖。
		return false
	}
	if NormalizeWorkflowFieldSource(field) != "" || field.RandomEnabled {
		return !isRunningHubAutomaticInternalBinding(node, field)
	}
	if !exists {
		return true
	}
	// 拉取参数时会保存所有 widget 的默认值；未修改项无需重复覆盖工作流。
	return encoded != workflowScalarString(original)
}

func isRunningHubAutomaticInternalBinding(node map[string]interface{}, field generation.WorkflowField) bool {
	if field.SourceAutomatic != nil && !*field.SourceAutomatic {
		return false
	}
	classType := strings.ToLower(strings.TrimSpace(workflowScalarString(node["class_type"])))
	if classType != "imageresize+" {
		return false
	}
	// 旧配置没有 sourceAutomatic，但 ImageResize+ 的宽高来源是按同名字段自动误判的。
	// 保留节点自身尺寸链；用户仍可将来源设为默认并明确修改静态值。
	return isRunningHubSizeSource(normalizeWorkflowSourceKey(NormalizeWorkflowFieldSource(field)))
}

func isRunningHubSizeSource(source string) bool {
	switch source {
	case "size", "imagesize", "sizewidth", "width", "imagewidth", "videowidth", "sizeheight", "height", "imageheight", "videoheight":
		return true
	default:
		return false
	}
}

func isRunningHubUnsafeInternalField(workflow map[string]interface{}, field generation.WorkflowField) bool {
	if field.SafeToOverride != nil && !*field.SafeToOverride {
		return true
	}
	classType := strings.ToLower(strings.TrimSpace(field.ClassType))
	if node, ok := workflow[strings.TrimSpace(field.NodeID)].(map[string]interface{}); ok {
		classType = strings.ToLower(strings.TrimSpace(workflowScalarString(node["class_type"])))
	}
	fieldName := strings.ToLower(strings.TrimSpace(field.FieldName))
	if classType == "int" && fieldName == "value" {
		return true
	}
	return classType == "imageresize+" && (fieldName == "width" || fieldName == "height" || fieldName == "multiple_of")
}

// RunningHubPromptFallback 在没有显式 Prompt 映射时选择最可能的文本输入节点。
// 负向提示词扣分，正向提示词与 ClipTextEncode 加分；结果按节点编号排序保证稳定。
func RunningHubPromptFallback(workflow map[string]interface{}, prompt string) []map[string]any {
	if strings.TrimSpace(prompt) == "" || len(workflow) == 0 {
		return nil
	}
	bestNodeID := ""
	bestFieldName := ""
	bestScore := -1000
	for _, nodeID := range sortedWorkflowNodeIDs(workflow) {
		node, ok := workflow[nodeID].(map[string]interface{})
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]interface{})
		if !ok {
			continue
		}
		fieldName, score, found := bestPromptInput(node, inputs)
		if !found {
			continue
		}
		if bestNodeID == "" || score > bestScore {
			bestNodeID, bestFieldName, bestScore = nodeID, fieldName, score
		}
	}
	if bestNodeID == "" {
		return nil
	}
	return []map[string]any{{"nodeId": bestNodeID, "fieldName": bestFieldName, "fieldValue": prompt}}
}

func sortedWorkflowNodeIDs(workflow map[string]interface{}) []string {
	nodeIDs := make([]string, 0, len(workflow))
	for nodeID := range workflow {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Slice(nodeIDs, func(i, j int) bool { return workflowNodeIDLess(nodeIDs[i], nodeIDs[j]) })
	return nodeIDs
}

// workflowNodeIDLess 按数值优先、非数值按字典序排序节点编号。
func workflowNodeIDLess(left string, right string) bool {
	leftNumber, leftErr := strconv.ParseInt(strings.TrimSpace(left), 10, 64)
	rightNumber, rightErr := strconv.ParseInt(strings.TrimSpace(right), 10, 64)
	if leftErr == nil && rightErr == nil {
		return leftNumber < rightNumber
	}
	return left < right
}

func bestPromptInput(node map[string]interface{}, inputs map[string]interface{}) (string, int, bool) {
	classType := strings.ToLower(strings.TrimSpace(workflowScalarString(node["class_type"])))
	metaTitle := strings.ToLower(strings.TrimSpace(WorkflowNodeMetaTitle(node)))
	fieldNames := make([]string, 0, len(inputs))
	for fieldName := range inputs {
		fieldNames = append(fieldNames, fieldName)
	}
	sort.Strings(fieldNames)
	bestFieldName := ""
	bestScore := -1000
	for _, fieldName := range fieldNames {
		if !isWorkflowPromptCandidate(fieldName, classType, metaTitle) || IsWorkflowLinkValue(inputs[fieldName]) {
			continue
		}
		score := workflowPromptCandidateScore(fieldName, classType, metaTitle)
		if bestFieldName == "" || score > bestScore {
			bestFieldName, bestScore = fieldName, score
		}
	}
	return bestFieldName, bestScore, bestFieldName != ""
}

func workflowPromptCandidateScore(fieldName string, classType string, metaTitle string) int {
	descriptor := strings.ToLower(strings.TrimSpace(fieldName + " " + metaTitle))
	score := 0
	if containsAnyWorkflowMarker(descriptor, "negative", "neg prompt", "负面", "反向", "负向") {
		score -= 100
	}
	if containsAnyWorkflowMarker(descriptor, "positive", "正面", "正向") {
		score += 20
	}
	if strings.Contains(classType, "cliptextencode") {
		score += 5
	}
	if IsWorkflowPromptFieldName(fieldName) {
		score += 2
	}
	return score
}

func containsAnyWorkflowMarker(value string, markers ...string) bool {
	for _, marker := range markers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

// IsWorkflowPromptFieldName 判断字段名是否本身就是提示词。
func IsWorkflowPromptFieldName(value string) bool {
	normalized := generation.NormalizeFieldName(value)
	switch normalized {
	case "text", "prompt", "positiveprompt", "positive", "caption", "description":
		return true
	default:
		return false
	}
}

func isWorkflowPromptCandidate(fieldName string, classType string, metaTitle string) bool {
	if IsWorkflowPromptFieldName(fieldName) {
		return true
	}
	if strings.ToLower(strings.TrimSpace(fieldName)) != "value" {
		return false
	}
	return containsAnyWorkflowMarker(classType+" "+metaTitle, "text", "string", "prompt", "提示词", "文本")
}

// WorkflowNodeMetaTitle 读取节点展示名；缺失时返回空串。
func WorkflowNodeMetaTitle(node map[string]interface{}) string {
	meta, _ := node["_meta"].(map[string]interface{})
	title := meta["title"]
	if title == nil {
		return ""
	}
	return fmt.Sprint(title)
}

// WorkflowFieldsBindPrompt 判断字段映射里是否已有显式 Prompt 来源。
func WorkflowFieldsBindPrompt(fields []generation.WorkflowField) bool {
	for _, field := range fields {
		if field.Enabled != nil && !*field.Enabled || strings.TrimSpace(field.NodeID) == "" || strings.TrimSpace(field.FieldName) == "" {
			continue
		}
		switch normalizeWorkflowSourceKey(NormalizeWorkflowFieldSource(field)) {
		case "prompt", "text", "positiveprompt", "positive":
			return true
		}
	}
	return false
}

// UpsertRunningHubNodeInfo 用回退项替换同节点同字段的默认值，避免提交重复项。
func UpsertRunningHubNodeInfo(items []map[string]any, overrides []map[string]any) []map[string]any {
	for _, override := range overrides {
		nodeID := strings.TrimSpace(workflowScalarString(override["nodeId"]))
		fieldName := strings.TrimSpace(workflowScalarString(override["fieldName"]))
		if !replaceRunningHubNodeInfo(items, nodeID, fieldName, override) {
			items = append(items, override)
		}
	}
	return items
}

func replaceRunningHubNodeInfo(items []map[string]any, nodeID string, fieldName string, override map[string]any) bool {
	for index, item := range items {
		if strings.TrimSpace(workflowScalarString(item["nodeId"])) == nodeID && strings.TrimSpace(workflowScalarString(item["fieldName"])) == fieldName {
			items[index] = override
			return true
		}
	}
	return false
}

// IsWorkflowLinkValue 识别工作流内部连接（[nodeID, outputIndex]），这类输入不能覆盖。
func IsWorkflowLinkValue(value interface{}) bool {
	items, ok := value.([]interface{})
	return ok && len(items) == 2 && fmt.Sprint(items[0]) != "" && isWorkflowIntegerLike(items[1])
}

func isWorkflowIntegerLike(value interface{}) bool {
	switch item := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float64:
		return item == float64(int(item))
	case interface{ String() string }:
		_, err := strconv.Atoi(strings.TrimSpace(item.String()))
		return err == nil
	default:
		return false
	}
}
