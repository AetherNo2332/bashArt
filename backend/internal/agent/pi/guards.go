package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"

	"yingce/backend/internal/kernel"
)

// GenerationAllowance returns the remaining parent-run generation budget.
// A nonpositive limit is unlimited, as in the persisted run contract.
func GenerationAllowance(limit, generations int) int {
	if limit <= 0 {
		return math.MaxInt32
	}
	return max(0, limit-generations)
}

// AssistantText 把 Pi 的 assistant 正文投影成纯文本：字符串原样返回，
// 分段内容只取 text 段并按行拼接。
func AssistantText(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := entry["text"].(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

// ReasoningText 只取 thinking 段；其他段不进入推理正文。
func ReasoningText(content any) string {
	items, ok := content.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok || entry["type"] != "thinking" {
			continue
		}
		if text, ok := entry["thinking"].(string); ok && text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

// SameToolArguments 比较两段参数语义是否相等：只有合法 JSON 对象才允许归一化，
// 非法或非对象参数只能逐字比较。
func SameToolArguments(left, right string) bool {
	var leftObject, rightObject map[string]any
	if decodeJSONObject(left, &leftObject) != nil || decodeJSONObject(right, &rightObject) != nil {
		return left == right
	}
	return reflect.DeepEqual(leftObject, rightObject)
}

// FinishArgumentsEquivalent 比较持久化的 finish_run 参数与重放参数。
// 参数被截断、非 JSON 或缺失都判不相等，避免恢复时静默改写续轮语义。
func FinishArgumentsEquivalent(callArguments string, recorded json.RawMessage) bool {
	if len(recorded) == 0 {
		return false
	}
	var left, right any
	if json.Unmarshal([]byte(callArguments), &left) != nil || json.Unmarshal(recorded, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// NativeUsageMatches 比较原生压缩步骤上报与持久化的用量。
func NativeUsageMatches(sent, stored json.RawMessage) bool {
	if len(sent) == 0 || string(sent) == "null" {
		return len(stored) == 0 || string(stored) == "null"
	}
	var a, b any
	if json.Unmarshal(sent, &a) != nil || json.Unmarshal(stored, &b) != nil {
		return false
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// ModelTaskContextOverflow 判断失败任务是否是"上下文超限"而不是限流。
// 限流可以被退避重试，超限重试无意义，必须走压缩或停止。
func ModelTaskContextOverflow(status, errText string) bool {
	if status != "failed" {
		return false
	}
	text := strings.ToLower(errText)
	if strings.Contains(text, "rate limit") || strings.Contains(text, "tokens per minute") {
		return false
	}
	for _, marker := range []string{
		"context_length_exceeded", "model_context_window_exceeded", "maximum context length",
		"context window exceeded", "context window exceeds limit", "prompt is too long",
		"input is too long", "exceeds the context window", "range of input length should be",
		"configured context size",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// SameFailure 比较持久化错误与任务错误；任务错误按 1000 字符截断后比对。
func SameFailure(recorded, taskError string) bool {
	return kernel.TruncateRunes(taskError, 1000) == recorded
}

// HasUnboundImage 判断图片引用里是否有尚未授权的外部资源键。
func HasUnboundImage(keys []string, authorized map[string]bool) bool {
	for _, key := range keys {
		if strings.HasPrefix(key, "resource:") && !authorized[key] {
			return true
		}
	}
	return false
}

// MissingHistoricalFinishCalls 找出历史里还没有配对 toolResult 的 finish_run 调用。
//
// 只在 assistant 批次内匹配：provider 可能在后来的步骤复用 call ID；已完成的历史
// 不需要数据库恢复或回执。
func MissingHistoricalFinishCalls(entries []SessionEntry) map[string]bool {
	missing := map[string]bool{}
	pending := map[string]string{}
	runID := ""
	for _, entry := range entries {
		var envelope struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Message struct {
				Role       string          `json:"role"`
				ToolCallID string          `json:"toolCallId"`
				Content    json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(entry.Entry, &envelope) != nil || envelope.Type != "message" {
			continue
		}
		if envelope.Message.Role == "toolResult" && runID == entry.RunID {
			delete(missing, pending[envelope.Message.ToolCallID])
			continue
		}
		pending, runID = map[string]string{}, entry.RunID
		if envelope.Message.Role != "assistant" {
			continue
		}
		var parts []struct{ Type, ID, Name string }
		if json.Unmarshal(envelope.Message.Content, &parts) != nil {
			continue
		}
		for _, part := range parts {
			if part.Type == "toolCall" && part.Name == "finish_run" {
				key := entry.RunID + "\x00" + envelope.ID + "\x00" + part.ID
				pending[part.ID], missing[key] = key, true
			}
		}
	}
	return missing
}

var errJSONSingleObject = errors.New("json value must be a single object")

func decodeJSONObject(raw string, target any) error {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || data[0] != '{' {
		return errJSONSingleObject
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errJSONSingleObject
	}
	return nil
}
