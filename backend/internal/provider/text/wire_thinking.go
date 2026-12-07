package text

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/generation"
	protocolcontract "yingce/backend/internal/protocol"
)

// ApplyThinking 按模型声明把思考档位写进上游请求体，返回是否开启了思考。
// 请求档位在任务创建与执行入口已校验；这里解析失败时不写参数。
func ApplyThinking(body map[string]any, input generation.Input, wire string) bool {
	if wire == protocolcontract.TextWireClaude {
		// Messages API no longer accepts sampling controls; remove them even when thinking is omitted.
		delete(body, "temperature")
		delete(body, "top_p")
		delete(body, "top_k")
	}
	plan, err := ResolvePlan(input, wire)
	if err != nil || plan.Level == "" || plan.Config == nil {
		return false
	}
	return WriteThinking(body, plan, wire, input.MaxOutputTokens)
}

// WriteThinking 按已解析的计划把思考参数写入请求体。
func WriteThinking(body map[string]any, plan Plan, wire string, maxOutputTokens int) bool {
	config := plan.Config
	level := plan.Level
	if level == LevelOff {
		writeDisabled(body, config, wire)
		return false
	}
	switch config.Switch.Kind {
	case SwitchEnableFlag:
		body["enable_thinking"] = true
	case SwitchThinkingType:
		body["thinking"] = map[string]any{"type": defaultString(config.Switch.OnValue, "enabled")}
	}
	switch config.Intensity.Kind {
	case IntensityEffort:
		field, ok := EffortField(config.Intensity.Field, wire)
		if !ok {
			return false
		}
		setField(body, field, defaultString(config.Intensity.Values[level], level))
		if wire == protocolcontract.TextWireClaude {
			body["thinking"] = map[string]any{"type": "adaptive"}
		}
	case IntensityBudget:
		field, ok := BudgetField(config.Intensity.Field, wire)
		if !ok {
			return false
		}
		budget := BudgetFor(config, level, OutputLimit(body, wire, maxOutputTokens))
		if wire == protocolcontract.TextWireClaude {
			body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
			ensureClaudeMaxTokens(body, budget, maxOutputTokens)
		} else {
			setField(body, field, budget)
		}
	case IntensityGeminiLevel:
		setField(body, "generationConfig.thinkingConfig.thinkingLevel", defaultString(config.Intensity.Values[level], level))
	case IntensityModelSuffix:
		if modelName, ok := body["model"].(string); ok && modelName != "" {
			suffix := config.Intensity.Values[level]
			if !strings.HasSuffix(modelName, suffix) {
				body["model"] = modelName + suffix
			}
		}
	}
	if wire == protocolcontract.TextWireResponses {
		if reasoning, ok := body["reasoning"].(map[string]any); ok {
			reasoning["summary"] = "auto"
		} else {
			body["reasoning"] = map[string]any{"summary": "auto"}
		}
	}
	return true
}

// OutputLimit 取本次请求的输出上限，预算按它的比例分配。
func OutputLimit(body map[string]any, wire string, maxOutputTokens int) int {
	for _, field := range []string{"max_tokens", "max_output_tokens", "max_completion_tokens"} {
		if value := IntFromAny(body[field]); value > 0 {
			return value
		}
	}
	if wire == WireGemini {
		if config, ok := body["generationConfig"].(map[string]any); ok {
			if value := IntFromAny(config["maxOutputTokens"]); value > 0 {
				return value
			}
		}
	}
	if maxOutputTokens > 0 {
		return maxOutputTokens
	}
	return BudgetFallbackLimit
}

// BudgetFor 计算某个档位的思考预算。
func BudgetFor(config *Config, level string, limit int) int {
	if budget := config.Intensity.Budgets[level]; budget > 0 {
		return budget
	}
	ratio := budgetRatios[level]
	if ratio == 0 {
		ratio = budgetRatios[LevelMedium]
	}
	budget := int(float64(limit) * ratio)
	if budget < BudgetFloor {
		budget = BudgetFloor
	}
	return budget
}

// ensureClaudeMaxTokens 保证 max_tokens 大于思考预算，并给正文和工具参数留出空间。
func ensureClaudeMaxTokens(body map[string]any, budget, maxOutputTokens int) {
	current := IntFromAny(body["max_tokens"])
	required := budget + BudgetFloor
	if current > budget {
		return
	}
	if maxOutputTokens > 0 && required > maxOutputTokens {
		required = maxOutputTokens
	}
	if required <= budget {
		required = budget + 1
	}
	body["max_tokens"] = required
}

func setField(body map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := body
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

// IntFromAny 把 JSON 解出的数字转成 int。
func IntFromAny(value any) int {
	switch number := value.(type) {
	case int:
		return number
	case int64:
		return int(number)
	case float64:
		return int(number)
	}
	return 0
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// MarkReasoningWire 给带思考内容的 Agent 结果记上产生它的协议。思考签名和
// reasoning_content 只能回传给同一协议，运行中换模型后必须丢弃。
func MarkReasoningWire(result map[string]any, wire string) {
	if result == nil {
		return
	}
	if stringField(result, "reasoning") != "" || len(InterfaceSlice(result["reasoningBlocks"])) > 0 {
		result["reasoningWire"] = wire
	}
}

// ReasoningPassback 是模型步交给 Pi 运行时保存的思考回传内容，随 Pi 的 thinking 块
// （thinkingSignature 字段）往返，下一步再还原到 canonical assistant 消息上。
type ReasoningPassback struct {
	Wire   string        `json:"wire"`
	Blocks []interface{} `json:"blocks,omitempty"`
}

// DecodeReasoningPassback 解析 Pi thinking 签名里的回传内容。
func DecodeReasoningPassback(raw string) (ReasoningPassback, bool) {
	var passback ReasoningPassback
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") || json.Unmarshal([]byte(raw), &passback) != nil || passback.Wire == "" {
		return ReasoningPassback{}, false
	}
	return passback, true
}

// CanonicalAssistantReasoning 把模型步结果里的思考内容整理成 canonical assistant 消息字段。
func CanonicalAssistantReasoning(message map[string]any, reasoning, wire string, blocks []interface{}) {
	if wire == "" {
		return
	}
	if wire == protocolcontract.TextWireClaude {
		if len(blocks) > 0 {
			message["reasoning_blocks"] = blocks
			message["reasoning_wire"] = wire
		}
		return
	}
	if wire == protocolcontract.TextWireChatCompletion && strings.TrimSpace(reasoning) != "" {
		message["reasoning_content"] = reasoning
		message["reasoning_wire"] = wire
	}
}

// AttachCanonicalAgentReasoning 只回传同协议产生的思考内容；Claude 块必须原样带签名。
// 原始协议内容不能按展示限制截断，整体状态容量仍由已有 checkpoint 边界校验。
func AttachCanonicalAgentReasoning(converted, message map[string]interface{}, claude bool) {
	wire := stringField(message, "reasoning_wire")
	if claude {
		if wire == protocolcontract.TextWireClaude {
			if blocks := InterfaceSlice(message["reasoning_blocks"]); len(blocks) > 0 {
				converted["reasoning_blocks"] = blocks
			}
		}
		return
	}
	if wire == protocolcontract.TextWireChatCompletion {
		if reasoning := stringField(message, "reasoning_content"); reasoning != "" {
			converted["reasoning_content"] = reasoning
		}
	}
}

// ClaudeToolLoopMissingThinking 判断会话是否停在一轮没有 Claude 思考块的工具循环里：
// 最后一条 user 消息之后存在工具调用，且最近的工具调用消息没有同协议的思考块。
func ClaudeToolLoopMissingThinking(source *generation.CanonicalAgentRequest) bool {
	if source == nil {
		return false
	}
	for index := len(source.Messages) - 1; index >= 0; index-- {
		message := source.Messages[index]
		switch {
		case stringField(message, "role") == "user":
			return false
		case stringField(message, "type") == "function_call":
			return true
		case stringField(message, "role") == "assistant" && len(CanonicalAgentToolCalls(message["tool_calls"])) > 0:
			return stringField(message, "reasoning_wire") != protocolcontract.TextWireClaude || len(InterfaceSlice(message["reasoning_blocks"])) == 0
		}
	}
	return false
}

func writeDisabled(body map[string]any, config *Config, wire string) {
	switch config.Switch.Kind {
	case SwitchEffortNone:
		if field, ok := EffortField(config.Intensity.Field, wire); ok {
			setField(body, field, "none")
		}
	case SwitchEnableFlag:
		body["enable_thinking"] = false
	case SwitchThinkingType:
		body["thinking"] = map[string]any{"type": "disabled"}
	case SwitchBudgetZero:
		if field, ok := BudgetField(config.Intensity.Field, wire); ok {
			setField(body, field, 0)
		}
	}
}
