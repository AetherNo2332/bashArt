package app

import "yingce/backend/internal/provider/text"

// EnsureChatCompletionStreamUsageRequest 为 Token 计费的流式 Chat Completions
// 请求开启最终 usage 块；非流式请求保持原样，避免改变普通接口合同。
func EnsureChatCompletionStreamUsageRequest(data []byte) ([]byte, error) {
	return text.EnsureChatCompletionStreamUsageRequest(data)
}

func ensureChatCompletionStreamUsage(payload map[string]any) error {
	return text.EnsureChatCompletionStreamUsage(payload)
}
