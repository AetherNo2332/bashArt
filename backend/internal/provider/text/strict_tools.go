package text

import "yingce/backend/internal/generation"

func StrictToolsEnabled(config *generation.ModelCapabilityConfig, rejected bool) bool {
	return !rejected && config != nil && config.Text != nil && config.Text.StrictTools != nil && *config.Text.StrictTools
}

func ApplyStrictTools(body map[string]interface{}, enabled bool) {
	if !enabled || body == nil {
		return
	}
	tools, ok := body["tools"].([]interface{})
	if !ok || len(tools) == 0 {
		return
	}
	for _, item := range tools {
		tool, _ := item.(map[string]interface{})
		function, _ := tool["function"].(map[string]interface{})
		if function == nil {
			continue
		}
		function["strict"] = true
	}
}

// stripAgentStrictTools 去掉 strict 标记（回退用）。
func StripStrictTools(body map[string]interface{}) bool {
	if body == nil {
		return false
	}
	tools, ok := body["tools"].([]interface{})
	if !ok {
		return false
	}
	changed := false
	for _, item := range tools {
		tool, _ := item.(map[string]interface{})
		function, _ := tool["function"].(map[string]interface{})
		if function == nil {
			continue
		}
		if _, exists := function["strict"]; exists {
			delete(function, "strict")
			changed = true
		}
	}
	return changed
}
