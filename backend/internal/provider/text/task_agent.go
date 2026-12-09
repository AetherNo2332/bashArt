package text

import (
	"context"
	"errors"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func (r Runner) RunAgentToolTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	// 浏览器持久化的是协议中立请求；资源水合和模型路由完成后才展开上游协议，
	// 防止供应商请求体反向污染任务记录，也避免切换模型时复用错误协议。
	if input.AgentRequests != nil && input.AgentRequests.Canonical != nil {
		_, declarative := generation.AgentProtocolAdapterForContext(ctx, input.Config.InterfaceType)
		wire := ThinkingWire(ctx, input.Config.InterfaceType, true)
		if wire == protocol.TextWireClaude && ClaudeToolLoopMissingThinking(input.AgentRequests.Canonical) {
			// 仅旧式预算思考要求工具续轮保留思考块；adaptive 可以合法跳过思考，不能据此降档。
			config := EffectiveConfig(input, wire)
			if config != nil && config.Intensity.Kind == IntensityBudget && LevelsContain(config.Levels, LevelOff) {
				input.TextOptions.ThinkingLevel = LevelOff
			}
		}
		if plan, err := ResolvePlan(input, wire); err == nil {
			// Omitted/auto uses the provider default and must keep same-wire reasoning;
			// only a resolved explicit off disables passback.
			input.AgentRequests.Canonical.PassReasoning = plan.Level != LevelOff
		}
		requests, err := ExpandCanonicalAgentRequest(input.AgentRequests.Canonical, input.Config, declarative)
		if err != nil {
			return nil, err
		}
		input.AgentRequests = requests
	}
	if adapter, ok := generation.AgentProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return r.RunDeclarativeAgentTask(ctx, input, adapter)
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
	body := CloneStringAnyMap(request)
	if protocol == "claude-api" && input.AgentRequests.Claude == nil {
		body = ClaudeAgentBody(body)
	}
	body["model"] = input.Config.Model
	ApplyAgentOutputLimit(body, AgentStepOutputLimit(input), protocol)
	r.Host.ApplyStrictTools(body, input.TextOptions.StrictTools)
	thinking := ApplyAgentThinking(body, input, protocol)
	NormalizeAgentToolChoice(body, thinking, protocol)
	result, err := r.PostAgentRequest(ctx, input, path, body, protocol)
	return r.RetryAgentToolCompatibility(ctx, input, path, body, protocol, result, err)
}

func AgentOutputTokens(input generation.Input) int {
	return CloudAgentOutputTokens(input.MaxOutputTokens, input.TextOptions.MaxOutputTokens, input.CapabilityMaxOutputTokens)
}

func ApplyAgentOutputLimit(body map[string]interface{}, limit int, protocol string) {
	if limit <= 0 {
		return
	}
	ApplyTextOutputLimit(body, limit, OutputLimitField(protocol))
}

func (r Runner) PostAgentRequest(ctx context.Context, input generation.Input, path string, body map[string]interface{}, protocol string) (map[string]interface{}, error) {
	if input.StreamText {
		return r.PostStreamingAgent(ctx, input.Config, path, body, protocol, input.OnTextDelta, input.OnReasoningDelta)
	}
	delete(body, "stream")
	var payload map[string]interface{}
	if err := r.Host.PostJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	return r.ParseAgentToolPayload(payload, protocol)
}

func AgentStepOutputLimit(input generation.Input) int { return AgentOutputTokens(input) }

func ApplyAgentThinking(body map[string]interface{}, input generation.Input, wire string) bool {
	if limit := AgentOutputTokens(input); limit > 0 {
		input.MaxOutputTokens = limit
	}
	return ApplyThinking(body, input, wire)
}

func (r Runner) RetryAgentToolCompatibility(ctx context.Context, input generation.Input, path string, body map[string]interface{}, protocol string, result map[string]interface{}, err error) (map[string]interface{}, error) {
	// 上游不认 strict：去掉标记重发一次，并记住这条线路（下次不再尝试）。
	if err != nil && input.TextOptions.StrictTools && r.Host.StrictToolsCompatibilityError(err) {
		if withoutStrict := CloneStringAnyMap(body); r.Host.StripStrictTools(withoutStrict) {
			r.Host.RememberStrictToolsRejected(input.Config.ChannelID, input.Config.ChannelModelKey)
			result, err = r.PostAgentRequest(ctx, input, path, withoutStrict, protocol)
		}
	}
	if protocol == "chat-completion" && IsAgentToolChoiceCompatibilityError(err) {
		if !IsAutoAgentToolChoice(body["tool_choice"]) {
			autoBody := CloneStringAnyMap(body)
			autoBody["tool_choice"] = "auto"
			result, err = r.PostAgentRequest(ctx, input, path, autoBody, protocol)
		}
		if IsAgentToolChoiceCompatibilityError(err) {
			withoutToolChoice := CloneStringAnyMap(body)
			delete(withoutToolChoice, "tool_choice")
			result, err = r.PostAgentRequest(ctx, input, path, withoutToolChoice, protocol)
		}
	}
	if protocol == "claude-api" && IsAgentToolChoiceCompatibilityError(err) {
		if choice, _ := body["tool_choice"].(map[string]interface{}); stringField(choice, "type") != "auto" {
			// Claude Opus 5.5、Sonnet 5.5 等模型不支持强制 tool_choice（any/tool），改用 auto 重发一次。
			autoBody := CloneStringAnyMap(body)
			autoBody["tool_choice"] = map[string]interface{}{"type": "auto"}
			result, err = r.PostAgentRequest(ctx, input, path, autoBody, protocol)
		}
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
