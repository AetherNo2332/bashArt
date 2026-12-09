package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
)

func runAgentToolTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	// 浏览器持久化的是协议中立请求；资源水合和模型路由完成后才展开上游协议，
	// 防止供应商请求体反向污染任务记录，也避免切换模型时复用错误协议。
	if input.AgentRequests != nil && input.AgentRequests.Canonical != nil {
		_, declarative := generation.AgentProtocolAdapterForContext(ctx, input.Config.InterfaceType)
		wire := textThinkingWire(ctx, input.Config.InterfaceType, true)
		if wire == protocol.TextWireClaude && claudeToolLoopMissingThinking(input.AgentRequests.Canonical) {
			// 仅旧式预算思考要求工具续轮保留思考块；adaptive 可以合法跳过思考，不能据此降档。
			config := effectiveTextThinkingConfig(input, wire)
			if config != nil && config.Intensity.Kind == ThinkingIntensityBudget && text.LevelsContain(config.Levels, ThinkingLevelOff) {
				input.TextOptions.ThinkingLevel = ThinkingLevelOff
			}
		}
		if plan, err := resolveTextThinkingPlan(input, wire); err == nil {
			// Omitted/auto uses the provider default and must keep same-wire reasoning;
			// only a resolved explicit off disables passback.
			input.AgentRequests.Canonical.PassReasoning = plan.Level != ThinkingLevelOff
		}
		requests, err := expandCanonicalAgentRequest(input.AgentRequests.Canonical, input.Config, declarative)
		if err != nil {
			return nil, err
		}
		input.AgentRequests = requests
	}
	if adapter, ok := generation.AgentProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return runDeclarativeAgentTask(ctx, input, adapter)
	}
	if input.AgentRequests == nil {
		return nil, errors.New("画布 Agent 工具请求缺少协议参数")
	}
	request := input.AgentRequests.ChatCompletion
	path := "/chat/completions"
	protocol := "chat-completion"
	if input.Config.InterfaceType == string(model.ChannelInterfaceOpenAIResponse) {
		request = input.AgentRequests.Responses
		path = "/responses"
		protocol = "responses"
	} else if input.Config.InterfaceType == string(model.ChannelInterfaceClaudeAPI) {
		if input.AgentRequests.Claude != nil {
			request = input.AgentRequests.Claude
		}
		path = "/messages"
		protocol = "claude-api"
	}
	if request == nil {
		return nil, errors.New("画布 Agent 工具请求缺少协议参数")
	}
	body := cloneStringAnyMap(request)
	if protocol == "claude-api" && input.AgentRequests.Claude == nil {
		body = claudeAgentBody(body)
	}
	body["model"] = input.Config.Model
	applyAgentOutputLimit(body, agentStepOutputLimit(input), protocol)
	applyAgentStrictTools(body, input.TextOptions.StrictTools)
	thinking := applyAgentThinking(body, input, protocol)
	normalizeAgentToolChoice(body, thinking, protocol)
	result, err := postAgentRequest(ctx, input, path, body, protocol)
	return retryAgentToolCompatibility(ctx, input, path, body, protocol, result, err)
}

// cloudAgentOutputTokens 取本次调用的输出上限。语义见 text.CloudAgentOutputTokens：
// 策略上限与模型物理上限取所有非零值中的最小值，0 表示不限制。
func cloudAgentOutputTokens(input canvasGenerationInput) int {
	return text.CloudAgentOutputTokens(input.MaxOutputTokens, input.TextOptions.MaxOutputTokens, input.CapabilityMaxOutputTokens)
}

// applyAgentOutputLimit 按协议写入输出上限字段名。
func applyAgentOutputLimit(body map[string]interface{}, limit int, protocol string) {
	if limit <= 0 {
		return
	}
	applyTextOutputLimit(body, limit, text.OutputLimitField(protocol))
}

// isAgentParallelToolCallsCompatibilityError 识别上游不认识 parallel_tool_calls 的报错。
func isAgentParallelToolCallsCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr providerPayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	return strings.Contains(message, "parallel_tool_calls") || strings.Contains(message, "parallel tool calls") || strings.Contains(message, "parallel_tool_call")
}

func postAgentRequest(ctx context.Context, input canvasGenerationInput, path string, body map[string]interface{}, protocol string) (map[string]interface{}, error) {
	if input.StreamText {
		return postStreamingAgent(ctx, input.Config, path, body, protocol, input.OnTextDelta, input.OnReasoningDelta)
	}
	delete(body, "stream")
	var payload map[string]interface{}
	if err := postJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	return parseAgentToolPayload(payload, protocol)
}

func agentStepOutputLimit(input canvasGenerationInput) int { return cloudAgentOutputTokens(input) }

func applyAgentThinking(body map[string]interface{}, input canvasGenerationInput, wire string) bool {
	if limit := cloudAgentOutputTokens(input); limit > 0 {
		input.MaxOutputTokens = limit
	}
	return applyTextThinking(body, input, wire)
}

func runDeclarativeAgentTask(ctx context.Context, input canvasGenerationInput, adapter protocol.AgentAdapter) (map[string]interface{}, error) {
	// 线格式取自插件声明的 agent 路径：Chat Completions / Responses / Messages 以外的
	// 接口（如 Gemini generateContent）由插件自己映射，宿主不往里补思考参数。
	wire := declaredAgentWire(ctx, input.Config.InterfaceType)
	knownWire := wire != ""
	if input.AgentRequests == nil {
		return nil, errors.New("画布 Agent 工具请求缺少协议参数")
	}
	request := map[string]any{
		"chatCompletion": input.AgentRequests.ChatCompletion,
		"responses":      input.AgentRequests.Responses,
		"claude":         input.AgentRequests.Claude,
		"gemini":         input.AgentRequests.Gemini,
	}
	spec, err := adapter.BuildAgent(ctx, protocol.AgentRequestContext{BaseURL: input.Config.BaseURL, Model: input.Config.Model, Request: request})
	if err != nil {
		return nil, err
	}
	if knownWire {
		body := protocolBodyObject(spec.Body)
		if body == nil {
			return nil, errors.New("声明式 Agent 请求体必须是 JSON 对象")
		}
		applyAgentOutputLimit(body, agentStepOutputLimit(input), wire)
		applyAgentStrictTools(body, input.TextOptions.StrictTools)
		thinking := applyAgentThinking(body, input, wire)
		normalizeAgentToolChoice(body, thinking, wire)
		spec.Body = body
		if input.StreamText {
			body["stream"] = true
			if wire == protocol.TextWireChatCompletion {
				if err := ensureChatCompletionStreamUsage(body); err != nil {
					return nil, err
				}
			}
			data, mime, parser, err := executeTextWireStream(ctx, input.Config, spec, body, wire, func() *streamingAgentParser {
				parser := newStreamingAgentParser(wire, input.OnTextDelta)
				parser.emitReasoning = input.OnReasoningDelta
				return parser
			})
			if err != nil {
				return nil, err
			}
			if strings.Contains(strings.ToLower(mime), "event-stream") {
				parser.flush()
				result, resultErr := parser.result()
				if resultErr == nil {
					attachProviderPiUsage(result, providerPiUsageFromBody(data, wire))
				}
				return result, resultErr
			}
			var payload map[string]interface{}
			if err := json.Unmarshal(data, &payload); err != nil {
				return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
			}
			return parseAgentToolPayload(payload, wire)
		}
	}
	if thinkingWire := textThinkingWire(ctx, input.Config.InterfaceType, true); thinkingWire != "" {
		// Gemini generateContent 等插件自定义线格式：请求体由插件映射，宿主只补思考参数。
		if body := protocolBodyObject(spec.Body); body != nil {
			applyAgentThinking(body, input, thinkingWire)
			spec.Body = body
		}
	}
	body, err := executeDeclarativeAgentWithGeminiCache(ctx, input, spec)
	if err != nil {
		return nil, err
	}
	// Known protocols must preserve stop reasons and provider usage for non-stream
	// requests too. Native compaction cannot accept a truncated summary as complete.
	if knownWire {
		var payload map[string]interface{}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
		}
		return parseAgentToolPayload(payload, wire)
	}
	parsed, err := adapter.ParseAgent(ctx, body)
	if err != nil {
		return nil, err
	}
	result := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": []interface{}{}}
	if parsed.Reasoning != "" {
		result["reasoning"] = parsed.Reasoning
	}
	attachProviderPiUsage(result, providerPiUsageFromManifestUsage(parsed.Usage))
	calls := make([]interface{}, 0, len(parsed.ToolCalls))
	for _, call := range parsed.ToolCalls {
		mapped := map[string]interface{}{
			"id":       call.ID,
			"type":     "function",
			"function": map[string]interface{}{"name": call.Name, "arguments": call.Arguments},
		}
		if call.ThoughtSignature != "" {
			mapped["thoughtSignature"] = call.ThoughtSignature
		}
		calls = append(calls, mapped)
	}
	result["toolCalls"] = calls
	if strings.TrimSpace(parsed.Text) == "" && len(calls) == 0 {
		return nil, errors.New("声明式 Agent 接口没有返回内容")
	}
	return result, nil
}

// executeDeclarativeAgentWithGeminiCache keeps explicit Prompt Cache entirely
// optional: cache creation, cleanup, and a single stale-cache rebuild can never
// turn a valid uncached Agent request into a failed run.
func executeDeclarativeAgentWithGeminiCache(ctx context.Context, input canvasGenerationInput, spec protocol.RequestSpec) ([]byte, error) {
	baseSpec, err := cloneProtocolRequestSpec(spec)
	if err != nil {
		return nil, err
	}
	executeSpec := baseSpec
	cacheUsed := false
	if input.Config.InterfaceType == officialGeminiAgentInterface {
		prepared, used, prepareErr := prepareOfficialGeminiAgentCache(ctx, input, baseSpec)
		if prepareErr != nil {
			log.Printf("gemini agent prompt cache unavailable: model=%s reason=%s", safeProviderModel(input.Config.Model), safeProviderLogError(prepareErr))
		} else {
			executeSpec, cacheUsed = prepared, used
		}
	}
	body, err := executeProtocolRequest(ctx, input.Config, executeSpec)
	if err == nil || input.Config.InterfaceType != officialGeminiAgentInterface || !cacheUsed || !geminiRequestUsesCachedContent(executeSpec) || !isGeminiCachedContentNotFound(err, stringValue(protocolBodyObject(executeSpec.Body)["cachedContent"])) {
		return body, err
	}

	resourceName := ""
	if body := protocolBodyObject(executeSpec.Body); body != nil {
		resourceName, _ = body["cachedContent"].(string)
	}
	if invalidateErr := invalidateOfficialGeminiAgentCache(ctx, input, baseSpec, resourceName); invalidateErr != nil {
		// The local identity is still removed whenever possible. Do not replace a
		// provider 404 with a cache bookkeeping error or skip the one rebuild.
		log.Printf("gemini agent prompt cache invalidation failed: model=%s reason=%s", safeProviderModel(input.Config.Model), safeProviderLogError(invalidateErr))
	}
	rebuilt, _, prepareErr := prepareOfficialGeminiAgentCacheMode(ctx, input, baseSpec, true)
	if prepareErr != nil {
		log.Printf("gemini agent prompt cache rebuild unavailable: model=%s reason=%s", safeProviderModel(input.Config.Model), safeProviderLogError(prepareErr))
		rebuilt = baseSpec
	}
	// The rebuilt request is intentionally executed only once. If it receives
	// another CachedContent 404, the first stale-cache recovery already happened;
	// preserve the provider error instead of recursively rebuilding forever.
	return executeProtocolRequest(ctx, input.Config, rebuilt)
}

func claudeAgentBody(request map[string]interface{}) map[string]interface{} {
	return text.ClaudeAgentBody(request)
}

func isAgentToolChoiceCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr providerPayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	return strings.Contains(message, "tool_choice") || strings.Contains(message, "tool choice") || strings.Contains(message, "tool-choice") || strings.Contains(message, "thinking mode")
}

func isAutoAgentToolChoice(value interface{}) bool {
	return text.IsAutoAgentToolChoice(value)
}

// parseAgentToolPayload 把完整上游响应解析成 Agent 结果；停止原因语义仍由 cloud agent 提供。
func parseAgentToolPayload(payload map[string]interface{}, protocol string) (map[string]interface{}, error) {
	return text.ParseAgentPayload(payload, protocol, text.StopReasonHooks{
		ApplyStopReason:       cloudAgentApplyStopReason,
		ApplyStopFacts:        cloudAgentApplyStopFacts,
		ResponsesStopReason:   cloudAgentResponsesStopReason,
		ResponsesStatusFailed: cloudAgentResponsesStatusFailed,
	})
}

func postStreamingAgent(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string), onReasoning ...func(string)) (map[string]interface{}, error) {
	body["stream"] = true
	if protocol == "chat-completion" {
		if err := ensureChatCompletionStreamUsage(body); err != nil {
			return nil, err
		}
	}
	parser := newStreamingAgentParser(protocol, onDelta)
	if len(onReasoning) > 0 {
		parser.emitReasoning = onReasoning[0]
	}
	data, mimeType, err := postStreamingBinary(ctx, config, path, body, parser.consume)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		var payload map[string]interface{}
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
		}
		return parseAgentToolPayload(payload, protocol)
	}
	parser.flush()
	result, resultErr := parser.result()
	if resultErr == nil {
		attachProviderPiUsage(result, providerPiUsageFromBody(data, protocol))
	}
	return result, resultErr
}

func retryAgentToolCompatibility(ctx context.Context, input canvasGenerationInput, path string, body map[string]interface{}, protocol string, result map[string]interface{}, err error) (map[string]interface{}, error) {
	// 上游不认 strict：去掉标记重发一次，并记住这条线路（下次不再尝试）。
	if err != nil && input.TextOptions.StrictTools && isAgentStrictToolsCompatibilityError(err) {
		if withoutStrict := cloneStringAnyMap(body); stripAgentStrictTools(withoutStrict) {
			cloudAgentRememberStrictToolsRejected(input.Config.ChannelID, input.Config.ChannelModelKey)
			result, err = postAgentRequest(ctx, input, path, withoutStrict, protocol)
		}
	}
	if protocol == "chat-completion" && isAgentToolChoiceCompatibilityError(err) {
		if !isAutoAgentToolChoice(body["tool_choice"]) {
			autoBody := cloneStringAnyMap(body)
			autoBody["tool_choice"] = "auto"
			result, err = postAgentRequest(ctx, input, path, autoBody, protocol)
		}
		if isAgentToolChoiceCompatibilityError(err) {
			withoutToolChoice := cloneStringAnyMap(body)
			delete(withoutToolChoice, "tool_choice")
			result, err = postAgentRequest(ctx, input, path, withoutToolChoice, protocol)
		}
	}
	if protocol == "claude-api" && isAgentToolChoiceCompatibilityError(err) {
		if choice, _ := body["tool_choice"].(map[string]interface{}); stringField(choice, "type") != "auto" {
			// Claude Opus 5.5、Sonnet 5.5 等模型不支持强制 tool_choice（any/tool），改用 auto 重发一次。
			autoBody := cloneStringAnyMap(body)
			autoBody["tool_choice"] = map[string]interface{}{"type": "auto"}
			result, err = postAgentRequest(ctx, input, path, autoBody, protocol)
		}
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
