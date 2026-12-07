package text

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// StopReasonHooks 把 agent 结果的停止原因语义留给调用方：cloud agent 的停止原因
// 分类属于会话运行时，text 子包只负责解析正文、工具调用和思考块。
type StopReasonHooks struct {
	ApplyStopReason       func(result map[string]interface{}, raw string)
	ApplyStopFacts        func(result map[string]interface{}, terminalEventSeen, stopReasonPresent, streamDoneSeen bool)
	ResponsesStopReason   func(status string, response map[string]interface{}) string
	ResponsesStatusFailed func(status string) bool
}

// ParseAgentPayload 把完整（非流式）上游响应解析成 Agent 结果。
func ParseAgentPayload(payload map[string]interface{}, protocolID string, hooks StopReasonHooks) (map[string]interface{}, error) {
	if err := ValidatePayload(payload); err != nil {
		return nil, err
	}
	result := map[string]interface{}{"mode": "text", "text": "", "toolCalls": []interface{}{}}
	AttachPiUsage(result, ProjectPiUsage([]map[string]any{payload}, protocolID))
	if protocolID == "responses" {
		return parseAgentResponsesPayload(payload, result, hooks)
	}
	if protocolID == "claude-api" {
		return parseAgentClaudePayload(payload, result, protocolID, hooks)
	}
	return parseAgentChatPayload(payload, result, protocolID, hooks)
}

func parseAgentClaudePayload(payload, result map[string]interface{}, protocolID string, hooks StopReasonHooks) (map[string]interface{}, error) {
	content := InterfaceSlice(payload["content"])
	calls := make([]interface{}, 0)
	var blocks []interface{}
	for _, value := range content {
		item, _ := value.(map[string]interface{})
		switch stringField(item, "type") {
		case "text":
			result["text"] = result["text"].(string) + stringField(item, "text")
		case "thinking":
			result["reasoning"] = reasoningString(result) + FirstNonEmpty(stringField(item, "thinking"), stringField(item, "text"))
			blocks = append(blocks, map[string]interface{}{"type": "thinking", "thinking": stringField(item, "thinking"), "signature": stringField(item, "signature")})
		case "redacted_thinking":
			blocks = append(blocks, map[string]interface{}{"type": "redacted_thinking", "data": stringField(item, "data")})
		case "tool_use":
			arguments, err := json.Marshal(item["input"])
			if err != nil {
				return nil, err
			}
			calls = append(calls, map[string]interface{}{"id": stringField(item, "id"), "type": "function", "function": map[string]interface{}{"name": stringField(item, "name"), "arguments": string(arguments)}})
		}
	}
	result["toolCalls"] = calls
	if len(blocks) > 0 {
		result["reasoningBlocks"] = blocks
	}
	MarkReasoningWire(result, protocolID)
	if result["text"] == "" && len(calls) == 0 {
		return nil, errors.New("Claude Agent 接口没有返回内容")
	}
	raw := stringField(payload, "stop_reason")
	hooks.ApplyStopReason(result, raw)
	hooks.ApplyStopFacts(result, true, strings.TrimSpace(raw) != "", true)
	return result, nil
}

func parseAgentChatPayload(payload, result map[string]interface{}, protocolID string, hooks StopReasonHooks) (map[string]interface{}, error) {
	choices := InterfaceSlice(payload["choices"])
	if len(choices) == 0 {
		return nil, errors.New("画布 Agent 接口没有返回 choices")
	}
	choice, _ := choices[0].(map[string]interface{})
	message, _ := choice["message"].(map[string]interface{})
	result["text"] = stringField(message, "content")
	if reasoning := FirstNonEmpty(stringField(message, "reasoning_content"), stringField(message, "reasoning")); reasoning != "" {
		result["reasoning"] = reasoning
	}
	calls := make([]interface{}, 0)
	for _, value := range InterfaceSlice(message["tool_calls"]) {
		item, _ := value.(map[string]interface{})
		function, _ := item["function"].(map[string]interface{})
		calls = append(calls, map[string]interface{}{"id": stringField(item, "id"), "type": "function", "function": map[string]interface{}{"name": stringField(function, "name"), "arguments": stringField(function, "arguments")}})
	}
	result["toolCalls"] = calls
	raw := stringField(choice, "finish_reason")
	hooks.ApplyStopReason(result, raw)
	hooks.ApplyStopFacts(result, true, strings.TrimSpace(raw) != "", true)
	MarkReasoningWire(result, protocolID)
	return result, nil
}

func parseAgentResponsesPayload(payload, result map[string]interface{}, hooks StopReasonHooks) (map[string]interface{}, error) {
	result["text"] = FirstNonEmpty(stringField(payload, "output_text"), ExtractResponseText(payload))
	if reasoning := ExtractResponseReasoning(payload); reasoning != "" {
		result["reasoning"] = reasoning
	}
	calls := make([]interface{}, 0)
	for _, value := range InterfaceSlice(payload["output"]) {
		item, _ := value.(map[string]interface{})
		if stringField(item, "type") != "function_call" {
			continue
		}
		calls = append(calls, map[string]interface{}{"id": FirstNonEmpty(stringField(item, "call_id"), stringField(item, "id")), "type": "function", "function": map[string]interface{}{"name": stringField(item, "name"), "arguments": stringField(item, "arguments")}})
	}
	result["toolCalls"] = calls
	// failed/cancelled 是这次调用没成功，不是"内容不完整"：按解析错误处理。
	rawStatus := stringField(payload, "status")
	if hooks.ResponsesStatusFailed(strings.TrimSpace(rawStatus)) {
		return nil, fmt.Errorf("上游返回 %s，这一步没有完成", rawStatus)
	}
	raw := hooks.ResponsesStopReason("", payload)
	hooks.ApplyStopReason(result, raw)
	// 非流式响应本身就是终态：terminalEventSeen/streamDoneSeen 都为真，
	// 只有"原因原文是否非空"需要如实记录。
	hooks.ApplyStopFacts(result, true, strings.TrimSpace(raw) != "", true)
	return result, nil
}

func reasoningString(result map[string]interface{}) string {
	value, _ := result["reasoning"].(string)
	return value
}

// NormalizeAgentToolChoice 在首个网络请求前归一化工具选择：
// Chat Completion 有工具时默认自动选择，显式 "auto" 只会降低兼容性；
// 推理端点也不认强制选择。无工具的子调用（如上下文摘要）省略 tools/tool_choice，
// 不发空数组：部分上游会拒绝空工具列表。
func NormalizeAgentToolChoice(body map[string]interface{}, thinking bool, protocolID string) {
	if protocolID == "chat-completion" || protocolID == "responses" || protocolID == "claude-api" {
		if len(mapsOf(body["tools"])) == 0 {
			delete(body, "tools")
			delete(body, "tool_choice")
			return
		}
	}
	if protocolID == "chat-completion" && (thinking || IsAutoAgentToolChoice(body["tool_choice"])) {
		delete(body, "tool_choice")
	}
	// Claude 开启思考时只接受 auto/none，强制工具调用会直接 400。
	if protocolID == "claude-api" && thinking {
		if choice, ok := body["tool_choice"].(map[string]interface{}); ok && stringField(choice, "type") != "auto" && stringField(choice, "type") != "none" {
			body["tool_choice"] = map[string]interface{}{"type": "auto"}
		}
	}
}

func mapsOf(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, v := range items {
			if m, ok := v.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		result = items
	}
	return result
}
