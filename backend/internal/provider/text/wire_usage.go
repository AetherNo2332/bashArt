package text

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// EnsureChatCompletionStreamUsageRequest 为 Token 计费的流式 Chat Completions
// 请求开启最终 usage 块；非流式请求保持原样，避免改变普通接口合同。
func EnsureChatCompletionStreamUsageRequest(data []byte) ([]byte, error) {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	stream, _ := payload["stream"].(bool)
	if !stream {
		return data, nil
	}
	if err := EnsureChatCompletionStreamUsage(payload); err != nil {
		return nil, err
	}
	return json.Marshal(payload)
}

// EnsureChatCompletionStreamUsage 往请求对象写入 stream_options.include_usage。
func EnsureChatCompletionStreamUsage(payload map[string]any) error {
	options := map[string]any{}
	if value, exists := payload["stream_options"]; exists {
		var ok bool
		options, ok = value.(map[string]any)
		if !ok {
			return errors.New("stream_options 必须是 JSON 对象")
		}
	}
	options["include_usage"] = true
	payload["stream_options"] = options
	return nil
}

// StreamUsageOptionRejectedResponse 判断上游是否明确拒收了宿主补上的 stream_options。
// 部分 OpenAI 兼容上游按严格 schema 校验，多出的字段直接返回 400/422；
// 被拒的请求没有进入生成，去掉该字段重试一次不会重复计费。
func StreamUsageOptionRejectedResponse(statusCode int, body []byte) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusUnprocessableEntity {
		return false
	}
	text := strings.ToLower(string(body))
	return strings.Contains(text, "stream_options") || strings.Contains(text, "include_usage")
}

// ProjectPiUsage 把上游上报的用量映射成 Pi 的字段名。只返回上游真实上报的指标；
// 缺失的用量保持未知，不能补零。计费仍走单独持久化的 API 调用日志。
func ProjectPiUsage(payloads []map[string]any, protocol string) map[string]any {
	if len(payloads) == 0 {
		return nil
	}
	usage := make(map[string]any)
	for _, payload := range payloads {
		usagePayload := payload
		if response, ok := payload["response"].(map[string]any); ok {
			usagePayload = mergeUsagePayload(payload, response)
		}
		if message, ok := payload["message"].(map[string]any); ok {
			usagePayload = mergeUsagePayload(usagePayload, message)
		}

		if providerUsage, ok := usagePayload["usage"].(map[string]any); ok {
			if protocol == "claude-api" {
				assignUsageValue(usage, "input", providerUsage, "input_tokens")
				assignUsageValue(usage, "output", providerUsage, "output_tokens")
				assignUsageValue(usage, "cacheRead", providerUsage, "cache_read_input_tokens")
				assignUsageValue(usage, "cacheWrite", providerUsage, "cache_creation_input_tokens", "cache_creation_tokens")
			} else {
				// OpenAI-compatible input counts include cached tokens when a split is
				// reported. Keep the split unknown when the provider omits it.
				assignUsageValue(usage, "input", providerUsage, "input_tokens", "prompt_tokens")
				assignUsageValue(usage, "output", providerUsage, "output_tokens", "completion_tokens")
				assignUsageValue(usage, "totalTokens", providerUsage, "total_tokens")
				assignUsageValue(usage, "cacheRead", providerUsage, "cached_tokens", "cache_read_input_tokens", "prompt_cache_hit_tokens")
				assignUsageValue(usage, "cacheWrite", providerUsage, "cache_write_tokens", "cache_creation_input_tokens", "cache_creation_tokens")
			}
			if protocol != "claude-api" {
				if details, ok := providerUsage["input_tokens_details"].(map[string]any); ok {
					assignUsageValue(usage, "cacheRead", details, "cached_tokens", "cache_read_input_tokens")
				}
				if details, ok := providerUsage["prompt_tokens_details"].(map[string]any); ok {
					assignUsageValue(usage, "cacheRead", details, "cached_tokens", "cache_read_input_tokens")
				}
			}
			if protocol == "claude-api" {
				assignUsageValue(usage, "totalTokens", providerUsage, "total_tokens")
			}
		}
		if metadata, ok := usagePayload["usageMetadata"].(map[string]any); ok {
			assignUsageValue(usage, "input", metadata, "promptTokenCount")
			assignUsageValue(usage, "output", metadata, "candidatesTokenCount")
			assignUsageValue(usage, "cacheRead", metadata, "cachedContentTokenCount")
			assignUsageValue(usage, "totalTokens", metadata, "totalTokenCount")
		}
	}
	if len(usage) == 0 {
		return nil
	}
	if protocol != "claude-api" {
		if input, inputOK := usage["input"].(int64); inputOK {
			if cacheRead, readOK := usage["cacheRead"].(int64); readOK {
				usage["input"] = max(input-cacheRead, int64(0))
			}
		}
	}
	return usage
}

func mergeUsagePayload(base, extra map[string]any) map[string]any {
	merged := make(map[string]any, len(base)+len(extra))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range extra {
		if _, exists := merged[key]; !exists {
			merged[key] = value
		}
	}
	return merged
}

func assignUsageValue(target map[string]any, name string, values map[string]any, keys ...string) {
	if value, ok := firstInt64Value(values, keys...); ok {
		target[name] = value
	}
}

func firstInt64Value(values map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		switch value := values[key].(type) {
		case float64:
			return int64(value), true
		case int64:
			return value, true
		case json.Number:
			parsed, err := value.Int64()
			return parsed, err == nil
		}
	}
	return 0, false
}

// ProjectManifestUsage 接受声明式供应商显式给出的 Pi 形状用量映射。
// 字段不合成：不完整的映射在 Pi 侧省略，原始供应商日志仍可用于计费。
func ProjectManifestUsage(values map[string]any) map[string]any {
	usage := make(map[string]any)
	for _, field := range []string{"input", "output", "cacheRead", "cacheWrite", "totalTokens"} {
		if value, ok := firstInt64Value(values, field); ok {
			usage[field] = value
		}
	}
	if len(usage) == 0 {
		return nil
	}
	return usage
}

// ProjectProviderUsage 接受声明式适配器已解码的原始 usage 对象。支持供应商原生
// usage 对象或显式 Pi 形状映射，并保持缺失指标为未知。
func ProjectProviderUsage(values map[string]any, protocol string) map[string]any {
	if usage := ProjectManifestUsage(values); usage != nil {
		return usage
	}
	if len(values) == 0 {
		return nil
	}
	body, err := json.Marshal(map[string]any{"usage": values})
	if err != nil {
		return nil
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	return ProjectPiUsage([]map[string]any{payload}, protocol)
}

// OutputLimitField 返回协议对应的输出上限字段名。
func OutputLimitField(protocol string) string {
	if protocol == "responses" {
		return "max_output_tokens"
	}
	return "max_tokens"
}

// CloudAgentOutputTokens 取本次调用的输出上限。
//
// 三条来源语义不同，必须分层而不是"谁先谁赢"：
//   - 策略上限（input.MaxOutputTokens / TextOptions.MaxOutputTokens；0 表示这一步不限制输出）；
//   - 模型物理上限（CapabilityMaxOutputTokens，渠道模型能力里声明的值）。
//
// 因此取所有非零值中的最小值：策略设 131072、能力 16384 → 16384；策略设 0（不限制）
// → 用能力值；两者都为 0 → 不限制（上游按剩余上下文放行）。
func CloudAgentOutputTokens(policy, textOption, capability int) int {
	limit := 0
	for _, candidate := range []int{policy, textOption, capability} {
		if candidate <= 0 {
			continue
		}
		if limit == 0 || candidate < limit {
			limit = candidate
		}
	}
	return limit
}
