package app

import (
	"context"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	protocolcontract "yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
)

func textThinkingWire(ctx context.Context, interfaceType string, agent bool) string {
	switch interfaceType {
	case string(model.ChannelInterfaceChatCompletion):
		return protocolcontract.TextWireChatCompletion
	case string(model.ChannelInterfaceOpenAIResponse):
		return protocolcontract.TextWireResponses
	case string(model.ChannelInterfaceClaudeAPI):
		return protocolcontract.TextWireClaude
	}
	wire := declaredTextWire(ctx, interfaceType)
	if agent {
		wire = declaredAgentWire(ctx, interfaceType)
	}
	if wire != "" {
		return wire
	}
	if adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, interfaceType); ok {
		summary := adapter.Metadata().Create
		if agent {
			summary = adapter.Metadata().Agent
		}
		if text.IsGeminiGenerateContentPath(protocolcontract.OperationPath(summary)) {
			return thinkingWireGemini
		}
	}
	if interfaceType == "" {
		// 旧任务没有接口类型时走 Responses 兜底，与 runLegacyTextTask 一致。
		return protocolcontract.TextWireResponses
	}
	return ""
}

// thinkingWireForProtocol 在后台保存模型配置时确定协议格式；确定不了返回空，只做通用校验。
func thinkingWireForProtocol(protocol string, registry *protocolcontract.Registry) string {
	return text.WireForProtocol(protocol, registry)
}

func isGeminiGenerateContentPath(path string) bool {
	return text.IsGeminiGenerateContentPath(path)
}

func resolveTextThinkingPlan(input canvasGenerationInput, wire string) (textThinkingPlan, error) {
	plan, err := text.ResolvePlan(input, wire)
	if err != nil {
		return textThinkingPlan{}, thinkingBadRequest(err)
	}
	return plan, nil
}

// applyTextThinking 按模型声明把思考档位写进上游请求体，返回是否开启了思考。
// 请求档位在任务创建与执行入口已校验；这里解析失败时不写参数。
func applyTextThinking(body map[string]interface{}, input canvasGenerationInput, wire string) bool {
	return text.ApplyThinking(body, input, wire)
}

func writeTextThinking(body map[string]interface{}, plan textThinkingPlan, wire string, maxOutputTokens int) bool {
	return text.WriteThinking(body, plan, wire, maxOutputTokens)
}

func intFromAny(value interface{}) int {
	return text.IntFromAny(value)
}

// markAgentReasoningWire 给带思考内容的 Agent 结果记上产生它的协议。思考签名和
// reasoning_content 只能回传给同一协议，运行中换模型后必须丢弃。
func markAgentReasoningWire(result map[string]interface{}, wire string) {
	text.MarkReasoningWire(result, wire)
}

// canonicalAssistantReasoning 把模型步结果里的思考内容整理成 canonical assistant 消息字段。
func canonicalAssistantReasoning(message map[string]any, reasoning, wire string, blocks []interface{}) {
	text.CanonicalAssistantReasoning(message, reasoning, wire, blocks)
}

// attachCanonicalAgentReasoning 只回传同协议产生的思考内容；Claude 块必须原样带签名。
func attachCanonicalAgentReasoning(converted, message map[string]interface{}, claude bool) {
	text.AttachCanonicalAgentReasoning(converted, message, claude)
}

// claudeToolLoopMissingThinking 判断会话是否停在一轮没有 Claude 思考块的工具循环里。
func claudeToolLoopMissingThinking(source *canonicalAgentRequest) bool {
	return text.ClaudeToolLoopMissingThinking(source)
}
