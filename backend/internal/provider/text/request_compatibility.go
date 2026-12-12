package text

import (
	"errors"
	"net/http"
	"strings"
	"yingce/backend/internal/generation"
)

func ShouldFallbackTextToChat(err error) bool {
	var httpErr generation.HTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	// 只在上游明确说这个路径不存在/不允许时，才把 Responses 换成 Chat Completions。
	// 502/503/504 是瞬时故障，换协议不会修好，还会把真正的上游故障伪装成“能力缺失后的第二次失败”。
	switch httpErr.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

func IsAgentParallelToolCallsCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr generation.PayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr generation.HTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	return strings.Contains(message, "parallel_tool_calls") || strings.Contains(message, "parallel tool calls") || strings.Contains(message, "parallel_tool_call")
}

func IsAgentToolChoiceCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr generation.PayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr generation.HTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	return strings.Contains(message, "tool_choice") || strings.Contains(message, "tool choice") || strings.Contains(message, "tool-choice") || strings.Contains(message, "thinking mode")
}
