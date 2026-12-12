// 普通文本任务的流式解析与增量推送（文本节点、提示词优化等非 Agent 场景）。
// 帧解析、协议增量提取与业务错误映射在 internal/provider/text，本文件只保留
// app 侧的请求发送与结果收口。

package app

import (
	"context"
	"errors"

	"yingce/backend/internal/provider/text"
)

func requestTextProvider(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, stream bool, onDelta func(string)) (providerTextResult, error) {
	if stream {
		return postStreamingTextResult(ctx, config, path, body, protocol, onDelta)
	}
	var payload map[string]interface{}
	if err := postJSON(ctx, config, path, body, &payload); err != nil {
		return providerTextResult{}, err
	}
	parsed, err := parseAgentToolPayload(payload, protocol)
	if err != nil {
		return providerTextResult{}, err
	}
	result := providerTextResult{Text: stringField(parsed, "text"), Reasoning: stringField(parsed, "reasoning"), Usage: providerResultUsage(parsed)}
	if result.Text == "" {
		return providerTextResult{}, errors.New("文本接口没有返回内容")
	}
	return result, nil
}

func postStreamingText(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (string, error) {
	result, err := postStreamingTextResult(ctx, config, path, body, protocol, onDelta)
	return result.Text, err
}

func postStreamingTextResult(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (providerTextResult, error) {
	// 文本创作与 Agent 共用同一套 SSE 解析，确保正文、推理摘要和供应商错误语义一致。
	parsed, err := postStreamingAgent(ctx, config, path, body, protocol, onDelta)
	if err != nil {
		return providerTextResult{}, err
	}
	result := providerTextResult{Text: stringField(parsed, "text"), Reasoning: stringField(parsed, "reasoning"), Usage: providerResultUsage(parsed)}
	if result.Text == "" {
		return providerTextResult{}, errors.New("流式文本接口没有返回内容")
	}
	return result, nil
}

func extractTextPayload(payload map[string]interface{}, protocol string) string {
	return text.ExtractTextPayload(payload, protocol)
}

func validateTextPayload(payload map[string]interface{}) error {
	return text.ValidatePayload(payload)
}

func parseTextEventStream(data []byte, protocol string) (string, error) {
	return text.ParseTextEventStream(data, protocol)
}

func streamContentText(value interface{}) string {
	return text.StreamContentText(value)
}

// streamingTextDeltaParser 保留 app 侧解析器名，实现委托 text 子包。
type streamingTextDeltaParser = text.StreamingTextDeltaParser

func newStreamingTextDeltaParser(protocol string, emit func(string)) *streamingTextDeltaParser {
	return text.NewStreamingTextDeltaParser(protocol, emit)
}

func extractResponseText(payload map[string]interface{}) string {
	return text.ExtractResponseText(payload)
}

func extractChatCompletionText(payload map[string]interface{}) string {
	return text.ExtractChatCompletionText(payload)
}
