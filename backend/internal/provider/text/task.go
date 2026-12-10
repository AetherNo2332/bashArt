package text

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func (r Runner) RunTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	if _, ok := generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return r.Host.DeclarativeTask(ctx, input)
	}
	switch input.Config.InterfaceType {
	case "chat-completion":
		return r.RunChatCompletionsTextTask(ctx, input)
	case "openai-response":
		return r.RunResponsesTextTask(ctx, input)
	case string(model.ChannelInterfaceClaudeAPI):
		return r.RunClaudeTextTask(ctx, input)
	}
	return r.RunLegacyTextTask(ctx, input)
}

func (r Runner) RunLegacyTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	responseInput, err := r.TextResponseInput(input)
	if err != nil {
		return nil, err
	}
	body := map[string]interface{}{"model": input.Config.Model, "input": responseInput}
	ApplyThinking(body, input, "responses")
	ApplyTextOutputLimit(body, input.MaxOutputTokens, "max_output_tokens")
	result, err := r.RequestTextProvider(ctx, input.Config, "/responses", body, "responses", input.StreamText, input.OnTextDelta)
	if err != nil {
		if !ShouldFallbackTextToChat(err) {
			return nil, err
		}
		result, chatErr := r.RunChatCompletionsTextTask(ctx, input)
		if chatErr == nil {
			return result, nil
		}
		return nil, fmt.Errorf("文本接口请求失败：Responses API %v；Chat Completions %v", err, chatErr)
	}
	return ProviderTextTaskResult(result), nil
}

func (r Runner) RunResponsesTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	responseInput, err := r.TextResponseInput(input)
	if err != nil {
		return nil, err
	}
	body := map[string]interface{}{"model": input.Config.Model, "input": responseInput}
	ApplyThinking(body, input, "responses")
	ApplyTextOutputLimit(body, input.MaxOutputTokens, "max_output_tokens")
	result, err := r.RequestTextProvider(ctx, input.Config, "/responses", body, "responses", input.StreamText, input.OnTextDelta)
	if err != nil {
		return nil, err
	}
	return ProviderTextTaskResult(result), nil
}

func (r Runner) RunChatCompletionsTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	messages := []map[string]interface{}{}
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		messages = append(messages, map[string]interface{}{"role": "system", "content": systemPrompt})
	}
	messages = append(messages, ValidatedTextHistory(input.TextHistory)...)
	userContent, err := r.TextChatContent(input)
	if err != nil {
		return nil, err
	}
	messages = append(messages, map[string]interface{}{"role": "user", "content": userContent})
	body := map[string]interface{}{"model": input.Config.Model, "messages": messages}
	ApplyThinking(body, input, "chat-completion")
	ApplyTextOutputLimit(body, input.MaxOutputTokens, "max_tokens")
	result, err := r.RequestTextProvider(ctx, input.Config, "/chat/completions", body, "chat-completion", input.StreamText, input.OnTextDelta)
	if err != nil {
		return nil, err
	}
	return ProviderTextTaskResult(result), nil
}

func (r Runner) RunClaudeTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	if len(input.ReferenceVideos) > 0 {
		return nil, errors.New("Claude API 当前不支持视频参考输入")
	}
	messages := make([]map[string]interface{}, 0, len(input.TextHistory)+1)
	for _, message := range ValidatedTextHistory(input.TextHistory) {
		messages = append(messages, message)
	}
	content, err := r.ClaudeTextContent(input)
	if err != nil {
		return nil, err
	}
	messages = append(messages, map[string]interface{}{"role": "user", "content": content})
	maxTokens := 4096
	if input.MaxOutputTokens > 0 {
		maxTokens = input.MaxOutputTokens
	}
	body := map[string]interface{}{"model": input.Config.Model, "max_tokens": maxTokens, "messages": messages}
	ApplyThinking(body, input, "claude-api")
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		body["system"] = systemPrompt
	}
	result, err := r.RequestTextProvider(ctx, input.Config, "/messages", body, "claude-api", input.StreamText, input.OnTextDelta)
	if err != nil {
		return nil, err
	}
	return ProviderTextTaskResult(result), nil
}
