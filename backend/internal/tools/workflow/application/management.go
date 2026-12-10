package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"yingce/backend/internal/outbound"
)

// RunningHubWorkflowFetchRequest 只用于独立工作流设置页，不进入 ModelChannel。
type RunningHubWorkflowFetchRequest struct {
	BaseURL      string `json:"baseUrl"`
	APIKey       string `json:"apiKey"`
	WalletAPIKey string `json:"walletApiKey"`
	UseWallet    bool   `json:"useWallet"`
	WorkflowID   string `json:"workflowId"`
	WebappID     string `json:"webappId,omitempty"`
	Title        string `json:"title,omitempty"`
	Capability   string `json:"capability,omitempty"`
}

func (s *Runtime) fetchRunningHubWorkflowInfo(ctx context.Context, req RunningHubWorkflowFetchRequest) (map[string]any, error) {
	workflowID := strings.TrimSpace(req.WorkflowID)
	if workflowID == "" {
		return nil, BadAuthRequest("workflowId 不能为空")
	}
	config, err := runningHubManagementConfig(req)
	if err != nil {
		return nil, err
	}
	root := runningHubRootURL(config.BaseURL)
	var response map[string]any
	if err := s.runningHubJSON(ctx, config, root+"/api/openapi/getJsonApiFormat", map[string]any{"apiKey": runningHubAPIKey(config), "workflowId": workflowID}, &response); err != nil {
		return nil, fmt.Errorf("拉取 RunningHub 工作流参数失败：%w", err)
	}
	data, _ := response["data"].(map[string]any)
	if data == nil {
		return nil, errors.New("RunningHub 工作流参数响应缺少 data")
	}
	workflow := map[string]any{}
	if prompt, ok := data["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
		if err := decodeJSON([]byte(prompt), &workflow); err != nil {
			return nil, fmt.Errorf("RunningHub 工作流 JSON 解析失败：%w", err)
		}
	} else if prompt, ok := data["prompt"].(map[string]any); ok {
		workflow = prompt
	}
	return map[string]any{"workflowId": workflowID, "kind": "workflow", "title": firstNonEmptyString(req.Title, workflowID), "fields": collectManagementWorkflowFields(workflow, req.Capability), "workflowJson": workflow, "raw": response}, nil
}

func (s *Runtime) fetchRunningHubAppInfo(ctx context.Context, req RunningHubWorkflowFetchRequest) (map[string]any, error) {
	webappID := strings.TrimSpace(req.WebappID)
	if webappID == "" {
		return nil, BadAuthRequest("webappId 不能为空")
	}
	config, err := runningHubManagementConfig(req)
	if err != nil {
		return nil, err
	}
	root := runningHubRootURL(config.BaseURL)
	var response map[string]any
	if err := s.runningHubJSON(ctx, config, root+"/api/webapp/apiCallDemo", map[string]any{
		"apiKey":   runningHubAPIKey(config),
		"webappId": webappID,
	}, &response); err != nil {
		return nil, fmt.Errorf("拉取 RunningHub App 参数失败：%w", err)
	}
	if code, valid := runningHubPayloadCode(response); valid && code != 0 {
		return nil, fmt.Errorf("拉取 RunningHub App 参数失败：%s", runningHubFailureMessage(response))
	}
	rawData, _ := response["data"].(map[string]any)
	result := map[string]any{"kind": "app", "webappId": webappID, "workflowId": webappID, "title": firstNonEmptyString(req.Title, webappID), "fields": []map[string]any{}, "raw": response}
	if rawData != nil {
		result["fields"] = normalizeManagementAppFields(rawData["nodeInfoList"], req.Capability)
	}
	return result, nil
}

func normalizeManagementAppFields(raw any, capability string) []map[string]any {
	items, _ := raw.([]any)
	fields := make([]map[string]any, 0, len(items))
	for _, item := range items {
		original, ok := item.(map[string]any)
		if !ok {
			continue
		}
		field := make(map[string]any, len(original)+3)
		for key, value := range original {
			field[key] = value
		}
		nodeID := strings.TrimSpace(stringValue(field["nodeId"]))
		fieldName := strings.TrimSpace(stringValue(field["fieldName"]))
		if nodeID == "" || fieldName == "" {
			continue
		}
		if stringValue(field["id"]) == "" {
			field["id"] = nodeID + "::" + fieldName
		}
		if _, exists := field["enabled"]; !exists {
			field["enabled"] = true
		}
		fieldType := strings.ToUpper(strings.TrimSpace(stringValue(field["fieldType"])))
		if fieldType == "" {
			fieldType = managementWorkflowFieldType(fieldName, field["fieldValue"], "")
			field["fieldType"] = fieldType
		}
		if strings.TrimSpace(stringValue(field["source"])) == "" {
			if isWorkflowPromptFieldName(fieldName) {
				field["source"] = "prompt"
				field["sourceAutomatic"] = true
			} else if source := managementAutomaticInputSource(fieldName, fieldType); source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
			} else {
				field["source"] = ""
				field["sourceAutomatic"] = false
			}
		}
		field["role"] = managementWorkflowFieldRole("", fieldName, fieldType, stringValue(field["source"]))
		field["safeToOverride"] = true
		fields = append(fields, field)
	}
	return applyManagementFieldDefaults(fields, capability)
}

func runningHubManagementConfig(req RunningHubWorkflowFetchRequest) (providerConfig, error) {
	config := providerConfig{BaseURL: strings.TrimSpace(req.BaseURL), APIKey: strings.TrimSpace(req.APIKey), RunningHubWalletKey: strings.TrimSpace(req.WalletAPIKey), RunningHubUseWallet: req.UseWallet}
	if config.BaseURL == "" {
		config.BaseURL = "https://www.runninghub.cn"
	}
	if _, err := outbound.ValidateOutboundURLForAPI(runningHubRootURL(config.BaseURL)); err != nil {
		return config, err
	}
	if runningHubAPIKey(config) == "" {
		return config, BadAuthRequest("请先填写 RunningHub 积分 API Key")
	}
	return config, nil
}

func collectManagementWorkflowFields(workflow map[string]any, capability string) []map[string]any {
	fields := make([]map[string]any, 0)
	promptNodeID := ""
	promptFieldName := ""
	if promptFields := runningHubPromptFallback(workflow, "prompt"); len(promptFields) > 0 {
		promptNodeID = strings.TrimSpace(stringValue(promptFields[0]["nodeId"]))
		promptFieldName = strings.TrimSpace(stringValue(promptFields[0]["fieldName"]))
	}
	nodeIDs := make([]string, 0, len(workflow))
	for nodeID := range workflow {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Slice(nodeIDs, func(i, j int) bool { return managementNodeIDLess(nodeIDs[i], nodeIDs[j]) })
	for _, nodeID := range nodeIDs {
		rawNode := workflow[nodeID]
		node, ok := rawNode.(map[string]any)
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			continue
		}
		classType := strings.TrimSpace(stringValue(node["class_type"]))
		fieldNames := make([]string, 0, len(inputs))
		for fieldName := range inputs {
			fieldNames = append(fieldNames, fieldName)
		}
		sort.Strings(fieldNames)
		for _, fieldName := range fieldNames {
			value := inputs[fieldName]
			if isWorkflowLinkValue(value) {
				continue
			}
			// 所有静态输入都保留在设置页，但内部参数默认关闭；危险数值字段
			// 额外标记为不可覆盖，并由提交端再次强制拦截。
			fieldType := managementWorkflowFieldType(fieldName, value, classType)
			label := fieldName
			if title := strings.TrimSpace(workflowNodeMetaTitle(node)); title != "" {
				label = title + " · " + fieldName
			}
			safeToOverride := managementWorkflowFieldSafeToOverride(classType, fieldName)
			role := managementWorkflowFieldRole(classType, fieldName, fieldType, "")
			field := map[string]any{"id": nodeID + "::" + fieldName, "nodeId": nodeID, "classType": classType, "fieldName": fieldName, "fieldValue": value, "fieldType": fieldType, "label": label, "role": role, "safeToOverride": safeToOverride, "enabled": safeToOverride && role != "internal", "source": "", "sourceAutomatic": false}
			if nodeID == promptNodeID && fieldName == promptFieldName {
				field["source"] = "prompt"
				field["sourceAutomatic"] = true
				field["required"] = true
				field["role"] = "prompt"
				field["enabled"] = true
			} else if source := managementAutomaticInputSource(fieldName, fieldType); source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
				field["role"] = "media"
				field["enabled"] = true
			}
			if isManagementSeedField(fieldName) {
				field["randomEnabled"] = true
			}
			fields = append(fields, field)
		}
	}
	return applyManagementFieldDefaults(fields, capability)
}

func managementWorkflowFieldSafeToOverride(classType string, fieldName string) bool {
	classKey := normalizeManagementFieldName(classType)
	fieldKey := normalizeManagementFieldName(fieldName)
	if classKey == "int" && fieldKey == "value" {
		return false
	}
	return classKey != "imageresize+" || (fieldKey != "width" && fieldKey != "height" && fieldKey != "multipleof")
}

func managementWorkflowFieldRole(classType string, fieldName string, fieldType string, source string) string {
	normalizedSource := normalizeManagementFieldName(source)
	if normalizedSource == "prompt" || normalizedSource == "text" || normalizedSource == "positiveprompt" || normalizedSource == "positive" {
		return "prompt"
	}
	if normalizedSource == "referenceimage" || normalizedSource == "image" || normalizedSource == "referencevideo" || normalizedSource == "video" || normalizedSource == "referenceaudio" || normalizedSource == "audio" || normalizedSource == "mask" {
		return "media"
	}
	if fieldType == "IMAGE" || fieldType == "VIDEO" || fieldType == "AUDIO" {
		return "media"
	}
	if !managementWorkflowFieldSafeToOverride(classType, fieldName) {
		return "internal"
	}
	key := normalizeManagementFieldName(fieldName)
	for _, candidate := range []string{"aspectratio", "ratio", "duration", "durationseconds", "seconds", "videoseconds", "quality", "resolution", "seed", "noiseseed", "steps", "step", "sigmapoints", "cfg", "cfgscale", "guidance", "guidancescale", "sampler", "samplername", "scheduler", "fps", "count", "batch", "batchsize", "generateaudio", "watermark", "negativeprompt", "systemprompt"} {
		if key == candidate {
			return "business"
		}
	}
	if strings.TrimSpace(classType) == "" {
		// AI App 返回的是公开参数列表，没有内部节点类型。
		return "business"
	}
	return "internal"
}

func applyManagementFieldDefaults(fields []map[string]any, capability string) []map[string]any {
	sort.SliceStable(fields, func(i, j int) bool {
		leftNode := strings.TrimSpace(stringValue(fields[i]["nodeId"]))
		rightNode := strings.TrimSpace(stringValue(fields[j]["nodeId"]))
		if leftNode != rightNode {
			return managementNodeIDLess(leftNode, rightNode)
		}
		return strings.TrimSpace(stringValue(fields[i]["fieldName"])) < strings.TrimSpace(stringValue(fields[j]["fieldName"]))
	})
	imageOrder := 0
	videoOrder := 0
	audioOrder := 0
	for _, field := range fields {
		applyManagementInputDefaults(field, capability)
		switch normalizeManagementFieldName(stringValue(field["source"])) {
		case "referenceimage", "image":
			imageOrder = applyManagementImageOrder(field, imageOrder)
		case "referencevideo", "video":
			videoOrder = applyManagementMediaIndex(field, videoOrder)
		case "referenceaudio", "audio":
			audioOrder = applyManagementMediaIndex(field, audioOrder)
		case "prompt", "text", "positiveprompt", "positive":
			setManagementRequired(field, true)
		case "mask":
			setManagementRequired(field, false)
		}
	}
	return fields
}

func applyManagementInputDefaults(field map[string]any, capability string) {
	fieldName := strings.TrimSpace(stringValue(field["fieldName"]))
	fieldType := strings.ToUpper(strings.TrimSpace(stringValue(field["fieldType"])))
	source := strings.TrimSpace(stringValue(field["source"]))
	sourceAutomatic, sourceAutomaticConfigured := field["sourceAutomatic"].(bool)
	if source == "" && (!sourceAutomaticConfigured || sourceAutomatic) {
		source = workflowDynamicSourceForMode(fieldName, fieldType, capability)
		if source != "" {
			field["source"] = source
			field["sourceAutomatic"] = true
		}
	}
	if isManagementSeedField(fieldName) {
		field["randomEnabled"] = true
	}
}

func setManagementRequired(field map[string]any, required bool) {
	if _, exists := field["required"]; !exists {
		field["required"] = required
	}
}

func applyManagementImageOrder(field map[string]any, order int) int {
	configured := managementIntValue(field["imageOrder"], 0)
	if configured <= 0 {
		order++
		configured = order
		field["imageOrder"] = configured
	} else if configured > order {
		order = configured
	}
	if _, exists := field["sourceIndex"]; !exists {
		field["sourceIndex"] = configured - 1
	}
	setManagementRequired(field, configured == 1)
	return order
}

func applyManagementMediaIndex(field map[string]any, order int) int {
	value, exists := field["sourceIndex"]
	index := managementIntValue(value, order)
	if !exists {
		field["sourceIndex"] = index
	}
	if index >= order {
		order = index + 1
	}
	setManagementRequired(field, index == 0)
	return order
}
